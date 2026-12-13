package config

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseUmask reads a umask written in octal, such as 002 or 0022: three or
// four octal digits, at most 777.
func ParseUmask(s string) (int, error) {
	s = strings.TrimSpace(s)
	n, err := strconv.ParseUint(s, 8, 16)
	if err != nil || len(s) < 3 || len(s) > 4 || n > 0o777 {
		return 0, fmt.Errorf("want three or four octal digits, at most 777, such as 002 or 0022")
	}
	return int(n), nil
}

// SetUmask makes UMASK, when set, the process's umask: every file and
// folder Kizuna creates asks for the full mode (0666, 0777) and the umask
// takes its bits away. Unset, the umask the process inherited stays and set
// is false. Read before anything is written, like TZ. A bad value, or any
// value on Windows, which has no umask, is an error and changes nothing.
func SetUmask() (mask int, set bool, err error) {
	raw := env("UMASK", "")
	if raw == "" {
		return 0, false, nil
	}
	mask, err = ParseUmask(raw)
	if err != nil {
		return 0, false, fmt.Errorf("bad UMASK %q: %w", raw, err)
	}
	if err := applyUmask(mask); err != nil {
		return 0, false, err
	}
	return mask, true, nil
}
