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

// editedClaudeCopy makes pdf, given to claude as a copy, and edits that copy.
func editedClaudeCopy(t *testing.T) (copyDir string) {
	t.Helper()
	h := sandbox(t)
	ok(t)(SetSkillHow("", HowCopy))
	ok(t)(CreateSkill("pdf", "Read PDFs", []string{"claude"}))
	copyDir = filepath.Join(h, ".claude/skills/pdf")
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(copyDir, "SKILL.md"), "---\nname: pdf\ndescription: Edited in claude\n---\n")
	return copyDir
}

// A backup folder that can't be looked in gave every name the same answer,
// and the search for a free one never ended, with the library locked.
func TestKeepEditStopsWhenBackupCantBeLookedIn(t *testing.T) {
	cl := editedClaudeCopy(t)
	was := backupTaken
	backupTaken = func(string) (bool, error) { return false, os.ErrPermission }
	t.Cleanup(func() { backupTaken = was })

	done := make(chan error, 1)
	go func() { _, err := RemoveSkill("pdf"); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("removed with the edit kept nowhere")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the removal never returned")
	}
	if !strings.Contains(read(t, filepath.Join(cl, "SKILL.md")), "Edited in claude") {
		t.Error("the edit is gone")
	}
}

// An edit made by a tool that keeps the times of what it writes (cp -p)
// looks as old as the copy: it is kept all the same when the skill goes.
func TestRemoveKeepsEditThatKeptItsTime(t *testing.T) {
	cl := editedClaudeCopy(t)
	old := time.Now().Add(-time.Hour)
	for _, p := range []string{filepath.Join(cl, "SKILL.md"), cl} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	ok(t)(RemoveSkill("pdf"))
	kept, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "claude", "skills", "pdf*", "SKILL.md"))
	if len(kept) != 1 || !strings.Contains(read(t, kept[0]), "Edited in claude") {
		t.Errorf("the edit isn't in the backups: %v", kept)
	}
}

// A project's copy that can't be read to its end is not known to be
// unedited: the skill stays, as it does for an agent's copy.
func TestRemoveStopsForUnreadableProjectCopy(t *testing.T) {
	_, proj := projectLib(t)
	ok(t)(ProjectCopy(proj, true))
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
	p := filepath.Join(proj, ".claude/skills/pdf")
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(p, "SKILL.md"), "---\nname: pdf\ndescription: Edited in the project\n---\n")
	blockSkillSubtree(t, proj, filepath.Join(p, "scripts"))

	if _, err := RemoveSkill("pdf"); err == nil {
		t.Error("removed with a copy that couldn't be read")
	}
	if !exists(skillDir("pdf")) {
		t.Error("the skill went")
	}
	if !strings.Contains(read(t, filepath.Join(p, "SKILL.md")), "Edited in the project") {
		t.Error("the project's edit is gone")
	}
}

// goneByCLI is grilling given to claude as a copy with an edit made in it,
// its SKILL.md taken out of ~/.agents/skills by a tool that left the folder
// (so its entry stays, with no source).
func goneByCLI(t *testing.T) (shared, cl string) {
	t.Helper()
	h := sandbox(t)
	shared = filepath.Join(h, ".agents/skills/grilling")
	skill(t, shared, "grilling", "Grill a plan")
	write(t, filepath.Join(shared, "notes.md"), "kept\n")
	ok(t)(SetSkillHow("", HowCopy))
	if _, err := ImportSkills([]string{"grilling"}); err != nil {
		t.Fatal(err)
	}
	ok(t)(SkillAgents("grilling", []string{"claude"}))
	cl = filepath.Join(h, ".claude/skills/grilling")
	if linked(cl) || !ours(cl, "grilling") {
		t.Fatal("claude hasn't magpie's copy")
	}
	if err := os.Remove(filepath.Join(shared, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	// the edit is newer than the source's change, so it wins
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(cl, "SKILL.md"), "---\nname: grilling\ndescription: Edited in claude\n---\n")
	return shared, cl
}

// A skill whose source lost its SKILL.md is given to no agent, yet its
// edited copy won the sync and was written over the source, bringing the
// SKILL.md back into a folder somebody else had emptied. The copy's edit
// is kept with the backups instead, and the source is left as it is.
func TestGoneSourceIsNotWrittenBackOver(t *testing.T) {
	shared, cl := goneByCLI(t)
	changeSomethingElse(t)
	if exists(filepath.Join(shared, "SKILL.md")) {
		t.Error("the source got its SKILL.md back")
	}
	kept, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "claude", "skills", "grilling*", "SKILL.md"))
	if len(kept) != 1 || !strings.Contains(read(t, kept[0]), "Edited in claude") {
		t.Errorf("the edit isn't in the backups: %v", kept)
	}
	if _, err := os.Lstat(cl); !os.IsNotExist(err) {
		t.Errorf("claude still has the copy: %v", err)
	}
}

// When the edit can't be kept, the copy that holds it stays.
func TestGoneSourceKeepsCopyWhenBackupFails(t *testing.T) {
	_, cl := goneByCLI(t)
	was := backupTaken
	backupTaken = func(string) (bool, error) { return false, os.ErrPermission }
	t.Cleanup(func() { backupTaken = was })
	// the edit that can't be kept is a problem the sync reports
	r, err := CreateSkill("other", "Another", []string{"codex"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) == 0 {
		t.Error("the edit that couldn't be kept was not reported")
	}
	if !strings.Contains(read(t, filepath.Join(cl, "SKILL.md")), "Edited in claude") {
		t.Error("the copy with the edit went with nothing kept")
	}
}

// changeSomethingElse is a change to another skill: the whole sync after
// it runs on the library as read, with the gone source marked.
func changeSomethingElse(t *testing.T) {
	t.Helper()
	ok(t)(CreateSkill("other", "Another", []string{"codex"}))
}

// A skill `npx skills remove` took away whose edit can't be kept stays,
// and so does the copy with the edit: the page's read doesn't sync it away.
func TestSkillsCLIRemoveBackupFailureKeepsCopy(t *testing.T) {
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
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(cl, "SKILL.md"), "---\nname: grilling\ndescription: Edited in claude\n---\n")
	os.RemoveAll(filepath.Join(shared, "grilling"))
	cliLock(t, lock)
	was := backupTaken
	backupTaken = func(string) (bool, error) { return false, os.ErrPermission }
	t.Cleanup(func() { backupTaken = was })

	if _, err := Read(nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, filepath.Join(cl, "SKILL.md")), "Edited in claude") {
		t.Error("the copy with the edit went with nothing kept")
	}
}
