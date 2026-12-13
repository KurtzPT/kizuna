//go:build !windows

package config

import "syscall"

// applyUmask sets the process's umask.
func applyUmask(mask int) error {
	syscall.Umask(mask)
	return nil
}
