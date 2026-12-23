package library

import (
	"os"
	"path/filepath"
	"testing"
)

// #9558: what dirLink just made must read through to its target before it
// counts as made. A link that reads as nothing — on Windows an untrusted
// junction, here a target that isn't there — is taken away and said, never
// a success for the agents to read a skill that isn't there.
func TestLinkToNothingIsNoSuccess(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pdf")
	if err := dirLink(filepath.Join(t.TempDir(), "gone"), p); err == nil {
		t.Fatal("a link that reads as nothing was reported made")
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("the link that reads as nothing was left: %v", err)
	}
}

// a link that does read through is made, and read past
func TestLinkMadeIsReadThrough(t *testing.T) {
	target := t.TempDir()
	write(t, filepath.Join(target, "SKILL.md"), "---\nname: pdf\n---\nRead PDFs\n")
	p := filepath.Join(t.TempDir(), "pdf")
	if err := dirLink(target, p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
		t.Errorf("the skill isn't read through the link: %v", err)
	}
}

// #9558: a relink back to a link that doesn't read through leaves the
// marked copy the agent already reads, edits and all, and no half-made
// link beside it.
func TestUnreadableRelinkKeepsTheCopy(t *testing.T) {
	h := sandbox(t)
	skill(t, skillDir("pdf"), "pdf", "Read PDFs")
	p := filepath.Join(h, ".claude/skills/pdf")
	os.MkdirAll(filepath.Dir(p), 0o755)
	// the marked copy link() falls back to on Windows; elsewhere link()
	// says the error, so the copy is made as a copy way does
	if err := copyIn(p, "pdf"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p, "notes.md"), "my notes\n")
	was := linkReads
	linkReads = func(link string) bool { return false }
	defer func() { linkReads = was }()
	if ok, err := relink("claude", p, "pdf"); ok || err != nil {
		t.Fatalf("relink to an unreadable link said %v, %v", ok, err)
	}
	if got := read(t, filepath.Join(p, "notes.md")); got != "my notes\n" {
		t.Errorf("the copy's edit is gone: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(p, marker)); err != nil {
		t.Errorf("the copy isn't marked any more: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(p), ".pdf.magpie-link")); !os.IsNotExist(err) {
		t.Errorf("the unreadable link was left beside the copy: %v", err)
	}
}
