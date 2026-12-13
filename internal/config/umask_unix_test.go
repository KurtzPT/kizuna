//go:build !windows

package config

import (
	"syscall"
	"testing"
)

// Not parallel: the umask belongs to the whole process.
func TestApplyUmask(t *testing.T) {
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })
	if err := ApplyUmask(0o27); err != nil {
		t.Fatal(err)
	}
	if got := syscall.Umask(0o022); got != 0o27 {
		t.Errorf("process umask %o, want 027", got)
	}
}
