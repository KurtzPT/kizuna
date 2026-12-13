package config

import (
	"fmt"
	"strconv"
	"strings"
)

func parseUmask(s string) (int, error) {
	s = strings.TrimSpace(s)
	n, err := strconv.ParseUint(s, 8, 16)
	if err != nil || len(s) < 3 || len(s) > 4 || n > 0o077 {
		return 0, fmt.Errorf("want a umask of three or four octal digits with the owner's digit 0, such as 002 or 022: " +
			"a umask takes bits away, so 002 gives files 664 and folders 775")
	}
	return int(n), nil
}

// Umask reads UMASK; set is false when it is unset or blank.
func Umask() (mask int, set bool, err error) {
	raw := env("UMASK", "")
	if raw == "" {
		return 0, false, nil
	}
	mask, err = parseUmask(raw)
	if err != nil {
		return 0, false, fmt.Errorf("bad UMASK %q: %w", raw, err)
	}
	return mask, true, nil
}
