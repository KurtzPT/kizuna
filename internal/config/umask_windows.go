package config

import "errors"

// ApplyUmask fails: Windows has no process umask.
func ApplyUmask(int) error { return errors.New("UMASK has no effect on Windows") }
