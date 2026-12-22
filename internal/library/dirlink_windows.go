//go:build windows

package library

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/appdir"
)

// dirLink makes link a link to the folder target. Windows lets a user make
// a symlink only with Developer Mode on or as an administrator (#973);
// without that it is a junction, which every user can make and most
// programs follow as they do a symlink to a folder; a Go program's walk
// may not, so the agents that skip one get copies (skipsJunctions). A
// junction can't point at a network share: that is still the symlink's
// error. What was made is read through before it counts as made (#9558).
func dirLink(target, link string) error {
	err := skillSymlink(target, link)
	if err == nil {
		if linkReads(link) {
			return nil
		}
		os.Remove(link)
		return errUnread
	}
	if !errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
		return err
	}
	if jerr := junction(target, link); jerr != nil {
		return err
	}
	if linkReads(link) {
		return nil
	}
	os.Remove(link)
	return errUnread
}

// symlink and junction are seams for the Windows fallback and its tests.
var skillSymlink = os.Symlink
var junction = appdir.Junction
