package config

import "errors"

// applyUmask fails: Windows files have no permission bits to mask.
func applyUmask(int) error { return errors.New("UMASK has no effect on Windows") }
