//go:build windows

package library

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// #973: a junction, what Windows links with when symlinks aren't allowed,
// is a link to the library's skill: magpie's own, and taking it away
// leaves the skill where it is.
func TestJunctionIsALink(t *testing.T) {
	h := sandbox(t)
	skill(t, skillDir("pdf"), "pdf", "Read PDFs")
	p := filepath.Join(h, ".claude/skills/pdf")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := junction(skillDir("pdf"), p); err != nil {
		t.Fatal(err)
	}
	if to, ok := linkTarget(p); !ok || filepath.Clean(to) != filepath.Clean(skillDir("pdf")) {
		t.Errorf("link target %q %v", to, ok)
	}
	if !ours(p, "pdf") {
		t.Error("magpie's junction isn't its own")
	}
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
		t.Errorf("the skill isn't read through the junction: %v", err)
	}
	if err := unlink(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("the junction is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(skillDir("pdf"), "SKILL.md")); err != nil {
		t.Errorf("taking the junction away took the skill: %v", err)
	}
	// a junction can't point at a share; nothing is left behind
	q := filepath.Join(h, "share")
	if junction(`\\server\share\pdf`, q) == nil {
		t.Error("a junction to a share")
	}
	if _, err := os.Lstat(q); !os.IsNotExist(err) {
		t.Errorf("a failed junction left %s: %v", q, err)
	}
}

// #6610: Antigravity skips a junction, so its junction from an older
// magpie is made a copy, a real folder (not ModeIrregular to a Go walk),
// in its own folder and in a project's .agents/skills.
func TestJunctionBlindJunctionBecomesCopy(t *testing.T) {
	h, cfg := antigravity(t)
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"agy"}))
	proj := filepath.Join(t.TempDir(), "app")
	write(t, filepath.Join(proj, ".git", "HEAD"), "ref: refs/heads/main\n")
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "pdf", []string{"agy"}))
	ps := []string{filepath.Join(cfg, "skills/pdf"), filepath.Join(proj, ".agents/skills/pdf")}
	for _, p := range ps {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
		if err := junction(skillDir("pdf"), p); err != nil {
			t.Fatal(err)
		}
	}
	ok(t)(Sync())
	for _, p := range ps {
		fi, err := os.Lstat(p)
		if err != nil || !fi.IsDir() || fi.Mode()&(os.ModeIrregular|os.ModeSymlink) != 0 || !ours(p, "pdf") {
			t.Errorf("%s: %v %v", p, fi, err)
			continue
		}
		es, err := os.ReadDir(filepath.Dir(p))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			if e.Name() == "pdf" && !e.IsDir() {
				t.Errorf("%s: a walk doesn't see a folder: %v", p, e.Type())
			}
		}
		if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
			t.Error(err)
		}
	}
}

// #9558: a junction the system won't read through (an untrusted mount
// point) was reported success, and the agents read a skill that isn't
// there. The read is had refuse here, as the system does on those
// machines: what was made is taken away, and the copy way at the caller
// has the skill there instead.
func TestUnreadableLinkIsNoSuccess(t *testing.T) {
	h := sandbox(t)
	skill(t, skillDir("pdf"), "pdf", "Read PDFs")
	p := filepath.Join(h, ".claude/skills/pdf")
	os.MkdirAll(filepath.Dir(p), 0o755)
	was := linkReads
	linkReads = func(link string) bool { return false }
	defer func() { linkReads = was }()
	if err := dirLink(skillDir("pdf"), p); err == nil {
		t.Fatal("a link that reads as nothing was reported made")
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("the unreadable link was left: %v", err)
	}
	if err := link(p, "pdf"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
		t.Errorf("the copy isn't read: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(p, marker)); err != nil {
		t.Errorf("the copy isn't marked: %v", err)
	}
}

// #9558: an unreadable junction must fall back to a managed copy, and a
// failed relink must leave an existing managed copy in place.
func TestUnreadableLinkFallsBackAndRelinkKeepsCopy(t *testing.T) {
	h := sandbox(t)
	skill(t, skillDir("pdf"), "pdf", "Read PDFs")
	p := filepath.Join(h, ".claude/skills/pdf")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}

	oldSymlink, oldJunction, oldReads := skillSymlink, junction, linkReads
	skillSymlink = func(string, string) error {
		return &os.LinkError{Op: "symlink", Err: windows.ERROR_PRIVILEGE_NOT_HELD}
	}
	junction = func(_, link string) error { return os.Mkdir(link, 0o755) }
	linkReads = func(string) bool { return false }
	t.Cleanup(func() {
		skillSymlink, junction, linkReads = oldSymlink, oldJunction, oldReads
	})

	if err := link(p, "pdf"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
		t.Fatalf("copy fallback isn't readable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p, marker)); err != nil {
		t.Fatalf("copy fallback isn't marked: %v", err)
	}
	if fi, err := os.Lstat(p); err != nil || !fi.IsDir() || linkEntry(fi) {
		t.Fatalf("copy fallback isn't a regular directory: %v %v", fi, err)
	}

	write(t, filepath.Join(p, "notes.md"), "keep this copy\n")
	ok, err := relink("claude", p, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("relink reported success for an unreadable link")
	}
	if _, err := os.Stat(filepath.Join(p, "notes.md")); err != nil {
		t.Fatalf("relink removed the existing copy: %v", err)
	}
	if got := read(t, filepath.Join(p, "notes.md")); got != "keep this copy\n" {
		t.Fatalf("existing copy changed: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(p), ".pdf.magpie-link")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed relink left its temporary link: %v", err)
	}
}
