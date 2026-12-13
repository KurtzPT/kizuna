// Package handedit tests a parser of a file users edit by hand in the data
// folder (kizuna.env, anime-list-custom.xml, imdb-custom.conf) against what
// editors and typos make of such a file. Only tests import it. The lint rule
// handedited makes every package that names such a file call Check.
package handedit

import (
	"bytes"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"testing"
)

// Check runs parse on sample, a valid file that uses every kind of line the
// format has, and on these variants of it:
//   - with a UTF-8 byte order mark, as Windows editors write it, and with
//     CRLF line ends: the same result as sample;
//   - with every number made the largest int (a loop counting up to it
//     wraps around forever) and 25 digits long (past any int), cut short at
//     each eighth of its length, empty, and a lone byte order mark: a
//     result, with no panic.
//
// A parser that never returns (a loop counting to a huge number) fails the
// run through go test's own -timeout: no timer here can be too short on a
// slow machine. parse's result is compared with reflect.DeepEqual: return
// what the caller acts on, with errors as their text.
func Check(t *testing.T, sample []byte, parse func([]byte) any) {
	t.Helper()
	want := parse(sample)
	for _, c := range []struct {
		name string
		data []byte
	}{
		{"a byte order mark", append([]byte("\xef\xbb\xbf"), sample...)},
		{"CRLF line ends", bytes.ReplaceAll(bytes.ReplaceAll(sample, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))},
	} {
		if got := parse(c.data); !reflect.DeepEqual(got, want) {
			t.Errorf("with %s: got %#v, want %#v as without", c.name, got, want)
		}
	}
	odd := [][]byte{nil, []byte("\xef\xbb\xbf"),
		digits.ReplaceAll(sample, []byte(strconv.Itoa(math.MaxInt))), digits.ReplaceAll(sample, []byte("9999999999999999999999999"))}
	for i := 1; i < 8; i++ {
		odd = append(odd, sample[:len(sample)*i/8])
	}
	for _, data := range odd {
		parse(data) // must return, and not panic
	}
}

var digits = regexp.MustCompile(`[0-9]+`)
