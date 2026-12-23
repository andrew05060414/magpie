package library

import (
	"errors"
	"os"
)

// errUnread is returned when a link just made does not read through to its
// target. The caller can then use its copy fallback instead.
var errUnread = errors.New("the link made doesn't read through to its target")

// linkReads reports whether a link can be traversed to its target.
var linkReads = func(link string) bool {
	_, err := os.Stat(link)
	return err == nil
}
