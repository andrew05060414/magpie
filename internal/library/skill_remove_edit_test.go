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
