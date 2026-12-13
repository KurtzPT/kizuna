//go:build !windows

package config

import "syscall"

func ApplyUmask(mask int) error {
	syscall.Umask(mask)
	return nil
}
