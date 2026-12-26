package library

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The Library row must not describe a file it cannot read as a missing folder.
func TestSkillViewUnreadableNotMissing(t *testing.T) {
	sandbox(t)
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	l.Skills = append(l.Skills, &Skill{Name: "readable-folder"})
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(skillDir("readable-folder"), "SKILL.md"), 0700); err != nil {
		t.Fatal(err)
	}
	if s := skillView(t, "readable-folder"); s.Missing || !s.MetadataUnavailable || s.Description != "" {
		t.Fatalf("an unreadable SKILL.md is not a missing folder: missing=%t description=%q", s.Missing, s.Description)
	}
}

// Simulate the GUI process refusing to open the installed junction while the
// directory expressly registered at installation still opens. No policy change
// and no redirection to a target supplied by the link is needed.
func TestSkillViewRegisteredFolderMetadata(t *testing.T) {
	sandbox(t)
	dir := skillDir("linked")
	source := filepath.Join(t.TempDir(), "registered")
	write(t, filepath.Join(source, "SKILL.md"), "registered contents")
	symlink(t, source, dir)
	registered := &Skill{Name: "linked", Source: &Source{Kind: "folder", Dir: source}}
	open := func(p string) (*os.Root, error) {
		if p == dir {
			return nil, os.ErrPermission
		}
		return os.OpenRoot(p)
	}
	data, err := readViewSkill(registered, open)
	if err != nil || string(data) != "registered contents" {
		t.Fatalf("registered link: data %q, err %v", data, err)
	}
	for _, s := range []*Skill{
		{Name: "linked"}, {Name: "linked", Source: &Source{Kind: "folder", Dir: t.TempDir()}},
		{Name: "linked", Source: &Source{Kind: "github", Dir: source}},
	} {
		if b, e := readViewSkill(s, open); !errors.Is(e, os.ErrPermission) || len(b) != 0 {
			t.Fatalf("unexpected target read for %+v: %q, %v", s.Source, b, e)
		}
	}
	if b, e := readViewSkill(registered, func(string) (*os.Root, error) { return nil, os.ErrPermission }); !errors.Is(e, os.ErrPermission) || len(b) != 0 {
		t.Fatalf("source denial: %q, %v", b, e)
	}
}

func TestSkillViewMetadataBoundaries(t *testing.T) {
	sandbox(t)
	src := t.TempDir()
	write(t, filepath.Join(src, "SKILL.md"), "external")
	copyDir := skillDir("copied")
	write(t, filepath.Join(copyDir, "SKILL.md"), "local")
	// A folder installation that fell back to copying uses the library copy.
	if b, err := readViewSkill(&Skill{Name: "copied", Source: &Source{Kind: "folder", Dir: src}}, os.OpenRoot); err != nil || string(b) != "local" {
		t.Fatalf("copy: %q, %v", b, err)
	}
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	symlink(t, missing, skillDir("broken"))
	if b, err := readViewSkill(&Skill{Name: "broken", Source: &Source{Kind: "folder", Dir: missing}}, os.OpenRoot); !errors.Is(err, os.ErrNotExist) || len(b) != 0 {
		t.Fatalf("broken: %q, %v", b, err)
	}
	symlink(t, filepath.Join(src, "SKILL.md"), filepath.Join(skillDir("leaf"), "SKILL.md"))
	if b, err := readViewSkill(&Skill{Name: "leaf"}, os.OpenRoot); !errors.Is(err, os.ErrPermission) || len(b) != 0 {
		t.Fatalf("terminal link: %q, %v", b, err)
	}
	redirected := filepath.Join(t.TempDir(), "redirected")
	symlink(t, src, redirected)
	symlink(t, redirected, skillDir("double"))
	if b, err := readViewSkill(&Skill{Name: "double", Source: &Source{Kind: "folder", Dir: redirected}}, os.OpenRoot); !errors.Is(err, os.ErrPermission) || len(b) != 0 {
		t.Fatalf("redirected source: %q, %v", b, err)
	}
}

func TestSkillViewRejectsChangedRoot(t *testing.T) {
	sandbox(t)
	source := filepath.Join(t.TempDir(), "registered")
	write(t, filepath.Join(source, "SKILL.md"), "original")
	symlink(t, source, skillDir("raced"))
	b, err := readViewSkill(&Skill{Name: "raced", Source: &Source{Kind: "folder", Dir: source}}, func(p string) (*os.Root, error) {
		if err := os.Rename(p, p+".before"); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(p, "SKILL.md"), "replacement")
		return os.OpenRoot(p)
	})
	if !errors.Is(err, os.ErrPermission) || len(b) != 0 {
		t.Fatalf("replacement: %q, %v", b, err)
	}
}

// The same registered folder alias must be unavailable while its target
// exists, but missing when the existing dangling-source check finds it gone.
// The missing classification does not permit reading the redirected source.
func TestSkillViewRegisteredAliasStatus(t *testing.T) {
	sandbox(t)
	parent := t.TempDir()
	for _, tc := range []struct {
		name    string
		missing bool
	}{
		{"present", false},
		{"missing", true},
	} {
		source := filepath.Join(parent, tc.name+"-source")
		if !tc.missing {
			write(t, filepath.Join(source, "SKILL.md"), "not a direct source")
		}
		alias := filepath.Join(parent, tc.name+"-alias")
		symlink(t, source, alias)
		symlink(t, alias, skillDir(tc.name))
		s := &Skill{Name: tc.name, Source: &Source{Kind: "folder", Dir: alias}}
		if data, err := readViewSkill(s, os.OpenRoot); !errors.Is(err, os.ErrPermission) || len(data) != 0 {
			t.Fatalf("%s: redirected metadata read: %q, %v", tc.name, data, err)
		}
		l, err := load()
		if err != nil {
			t.Fatal(err)
		}
		l.Skills = append(l.Skills, s)
		if err := l.save(); err != nil {
			t.Fatal(err)
		}
		v := skillView(t, tc.name)
		if v.Missing != tc.missing || v.MetadataUnavailable == tc.missing || v.Description != "" {
			t.Errorf("%s: missing=%t unavailable=%t description=%q", tc.name, v.Missing, v.MetadataUnavailable, v.Description)
		}
	}
}
