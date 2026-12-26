package library

import (
	"io"
	"os"
	"path/filepath"
)

// An installed folder can have a junction that Windows does not traverse in
// the GUI. Read its independently registered directory only while it is still
// the exact link installed. Never substitute a displayed or discovered target.
func readViewSkill(s *Skill, openRoot func(string) (*os.Root, error)) ([]byte, error) {
	dir := skillDir(s.Name)
	var approved os.FileInfo
	if src := s.Source; src != nil && src.Kind == "folder" && filepath.IsAbs(src.Dir) {
		if to, err := os.Readlink(dir); err == nil {
			if !filepath.IsAbs(to) {
				to = filepath.Join(filepath.Dir(dir), to)
			}
			if filepath.Clean(to) != filepath.Clean(src.Dir) {
				return nil, os.ErrPermission
			}
			fi, err := os.Lstat(src.Dir)
			if err != nil {
				return nil, err
			}
			if !fi.IsDir() || linkEntry(fi) {
				return nil, os.ErrPermission
			}
			dir, approved = src.Dir, fi
		}
	}
	root, err := openRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if approved != nil {
		actual, err := root.Stat(".")
		if err != nil {
			return nil, err
		}
		if !os.SameFile(approved, actual) {
			return nil, os.ErrPermission
		}
	}
	const file = "SKILL.md"
	before, err := root.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, os.ErrPermission
	}
	f, err := root.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, after) {
		return nil, os.ErrPermission
	}
	return io.ReadAll(f)
}
