package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A skill removed before a sync took an edit made in one of magpie's
// copies of it (the one in ~/.agents/skills that Antigravity reads, or
// an agent's own) lost the edit: the sync after unlinked the copy, and
// the backup held the library's old SKILL.md. The edited copies are kept
// with the backups.
func TestRemoveSkillKeepsEditsInCopies(t *testing.T) {
	h, _ := antigravity(t)
	// no agent whose folder ~/.agents/skills is (Goose)
	os.RemoveAll(filepath.Join(h, ".config/goose"))
	os.Remove(filepath.Join(h, "bin/goose"))
	os.Remove(filepath.Join(h, "bin/goose.exe"))
	// the app too, where it is found: agy gets the folder only when both do
	agyAt(t, map[string]string{"agy": "1.5.30", "antigravity": "2.36.0"})
	ok(t)(SetSkillsWhere(SkillsInShared))
	ok(t)(SetSkillHow("claude", HowCopy))
	ok(t)(CreateSkill("pdf", "Read PDFs", []string{"agy", "claude"}))
	copies := map[string]string{ // by the backup's folder for it
		"agents": filepath.Join(sharedSkillsDir(), "pdf"),
		"claude": filepath.Join(h, ".claude/skills/pdf"),
	}
	for who, p := range copies {
		if linked(p) || !ours(p, "pdf") {
			t.Fatalf("%s isn't magpie's copy", p)
		}
		time.Sleep(20 * time.Millisecond)
		write(t, filepath.Join(p, "SKILL.md"), "---\nname: pdf\ndescription: Edited in "+who+"\n---\n")
	}

	ok(t)(RemoveSkill("pdf"))
	for who, p := range copies {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", p, err)
		}
		kept, _ := filepath.Glob(filepath.Join(BackupDir(), "*", who, "skills", "pdf*", "SKILL.md"))
		if len(kept) != 1 || !strings.Contains(read(t, kept[0]), "Edited in "+who) {
			t.Errorf("the edit in %s isn't in the backups: %v", p, kept)
		}
	}
}

// Unticking an agent took its copy out before takeEdits, which looked at
// ticked agents only, had seen an edit made in it: the edit was gone. It
// is taken into the library first, as a sync a moment earlier would have.
func TestUntickedAgentsEditIsTaken(t *testing.T) {
	h := sandbox(t)
	ok(t)(SetSkillHow("", HowCopy))
	ok(t)(CreateSkill("pdf", "Read PDFs", []string{"claude", "codex"}))
	cl := filepath.Join(h, ".claude/skills/pdf")
	cx := filepath.Join(h, ".codex/skills/pdf")
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(cl, "SKILL.md"), "---\nname: pdf\ndescription: Edited in claude\n---\n")

	ok(t)(SkillAgents("pdf", []string{"codex"}))
	if _, err := os.Lstat(cl); !os.IsNotExist(err) {
		t.Errorf("claude still has it: %v", err)
	}
	for _, p := range []string{skillDir("pdf"), cx} {
		if !strings.Contains(read(t, filepath.Join(p, "SKILL.md")), "Edited in claude") {
			t.Errorf("%s hasn't the edit", p)
		}
	}
}

// Removed with no backup, a skill with an edit no sync has taken is not
// removed, and says why: the user asked for nothing to be kept, not for
// the edit to be thrown away. After a sync takes the edit, it goes.
func TestRemoveWithoutBackupRefusesUnsyncedEdit(t *testing.T) {
	h := sandbox(t)
	ok(t)(SetSkillHow("", HowCopy))
	ok(t)(CreateSkill("pdf", "Read PDFs", []string{"claude"}))
	cl := filepath.Join(h, ".claude/skills/pdf")
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(cl, "SKILL.md"), "---\nname: pdf\ndescription: Edited in claude\n---\n")

	_, err := RemoveSkillsHow([]string{"pdf"}, false)
	if err == nil || !strings.Contains(err.Error(), cl) || !strings.Contains(err.Error(), "library sync") {
		t.Fatalf("not refused with the copy and what to do: %v", err)
	}
	if !strings.Contains(read(t, filepath.Join(cl, "SKILL.md")), "Edited in claude") || !exists(filepath.Join(skillDir("pdf"), "SKILL.md")) {
		t.Fatal("the refused removal changed something")
	}

	ok(t)(Sync())
	ok(t)(RemoveSkillsHow([]string{"pdf"}, false))
	for _, p := range []string{cl, skillDir("pdf")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", p, err)
		}
	}
}

// A skill `npx skills remove` took away leaves the library by itself, its
// folder gone: an edit in a copy is the only one left, and is kept with
// the backups, the user having chosen nothing about them.
func TestSkillsCLIRemoveKeepsUnsyncedEdit(t *testing.T) {
	h := sandbox(t)
	shared := filepath.Join(h, ".agents/skills")
	lock := filepath.Join(h, ".agents/.skill-lock.json")
	skill(t, filepath.Join(shared, "grilling"), "grilling", "Grill a plan")
	cliLock(t, lock, "grilling")
	ok(t)(SetSkillHow("", HowCopy))
	if _, err := ImportSkills([]string{"grilling"}); err != nil {
		t.Fatal(err)
	}
	ok(t)(SkillAgents("grilling", []string{"claude"}))
	cl := filepath.Join(h, ".claude/skills/grilling")
	if linked(cl) || !ours(cl, "grilling") {
		t.Fatal("claude hasn't magpie's copy")
	}
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(cl, "SKILL.md"), "---\nname: grilling\ndescription: Edited in claude\n---\n")
	os.RemoveAll(filepath.Join(shared, "grilling"))
	cliLock(t, lock)

	ok(t)(Sync())
	if _, err := os.Lstat(cl); !os.IsNotExist(err) {
		t.Errorf("claude still has it: %v", err)
	}
	kept, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "claude", "skills", "grilling", "SKILL.md"))
	if len(kept) != 1 || !strings.Contains(read(t, kept[0]), "Edited in claude") {
		t.Errorf("the edit isn't in the backups: %v", kept)
	}
}
