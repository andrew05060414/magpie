package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinkToNothingIsNoSuccess(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pdf")
	if err := dirLink(filepath.Join(t.TempDir(), "gone"), p); err == nil {
		t.Fatal("a link that reads as nothing was reported made")
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("the link that reads as nothing was left: %v", err)
	}
}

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
