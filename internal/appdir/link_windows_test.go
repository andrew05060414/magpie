//go:build windows

package appdir

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestJunctionRejectsUntrustedMountPoint(t *testing.T) {
	const errorUntrustedMountPoint = windows.Errno(448)
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	old := verifyJunction
	verifyJunction = func(string) error {
		return &os.PathError{Op: "stat", Path: link, Err: errorUntrustedMountPoint}
	}
	t.Cleanup(func() { verifyJunction = old })

	err := Junction(target, link)
	if !errors.Is(err, errorUntrustedMountPoint) {
		t.Fatalf("Junction error = %v, want ERROR_UNTRUSTED_MOUNT_POINT", err)
	}
	if _, statErr := os.Lstat(link); !os.IsNotExist(statErr) {
		t.Fatalf("failed junction remains: %v", statErr)
	}
}
