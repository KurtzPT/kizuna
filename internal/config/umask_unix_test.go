//go:build !windows

package config

import (
	"syscall"
	"testing"
)

// Not parallel, and the umask is put back: it belongs to the whole process.
func TestSetUmaskApplies(t *testing.T) {
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })
	t.Setenv("UMASK", "0027")
	if mask, set, err := SetUmask(); mask != 0o27 || !set || err != nil {
		t.Fatalf("SetUmask() = %o, %v, %v", mask, set, err)
	}
	if got := syscall.Umask(0o022); got != 0o27 {
		t.Errorf("process umask %o, want 027", got)
	}
}
