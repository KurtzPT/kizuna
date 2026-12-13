package imdb

import (
	"testing"

	"kizuna/internal/handedit"
)

// imdb-custom.conf as users edit it: a byte order mark, CRLF, huge numbers,
// a file cut short.
func TestFixesFileHandEdited(t *testing.T) {
	sample := "# comment\n[tt0953916]   # Air Gear\nimdb S1E6 = extra\nimdb S1E7-8 = extra\ntvdb S2E5 = none\n" +
		"tvdb S2E6-7 = none\ntvdb S2E8 = imdb S2E7\ntvdb S0E1 = tt1234567\nbad line\n[nope]\ntvdb S1E1 = none\n"
	handedit.Check(t, []byte(sample), func(data []byte) any {
		fixes, problems := parseFixes(data)
		return [2]any{fixes, problems}
	})
}
