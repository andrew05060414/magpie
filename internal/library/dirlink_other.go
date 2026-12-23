//go:build !windows

package library

import "os"

// dirLink makes link a link to the folder target, and rejects one that does
// not read through to it.
func dirLink(target, link string) error {
	err := os.Symlink(target, link)
	if err == nil && !linkReads(link) {
		os.Remove(link)
		return errUnread
	}
	return err
}
