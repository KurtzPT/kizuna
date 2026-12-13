// Package handedit tests a parser of a file users edit by hand in the data
// folder against what editors and typos make of such a file. Such a file is
// named <name>.env, <name>.conf or <name>-custom.<ext>, and the lint rule
// handedited fails a package that names one in its code without calling
// Check once per name in its tests. Only tests import this package.
package handedit

import (
	"bytes"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

// MaxGrowth: how many more entries one number of the sample may make the
// parsed result hold, at most. A range with one end made huge (S1E1-99999,
// start="1" end="99999") must be refused or capped below it: a parser that
// counts it out builds a list as long as the number, on every load.
const MaxGrowth = 10000

// Check runs parse on sample, a valid file that uses every kind of line the
// format has, and on these variants of it:
//   - with a UTF-8 byte order mark, as Windows editors write it, and with
//     CRLF line ends: the same result as sample;
//   - with one number at a time made 99999, the largest int, or 25 digits
//     long: a result, with no panic, holding at most MaxGrowth more entries
//     than sample's (entries: the elements of every slice and map in it);
//   - cut short at each eighth of its length, empty, and a lone byte order
//     mark: a result, with no panic.
//
// A parser that never returns fails through go test's -timeout, so Check has
// no timer of its own. Results are compared with reflect.DeepEqual: return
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
	base := entries(reflect.ValueOf(want))
	// 99999 first, for every number: a parser with no range cap fails here,
	// naming the number, before the largest int would hang it.
	for _, n := range []string{"99999", strconv.Itoa(math.MaxInt), "9999999999999999999999999"} {
		for _, at := range digits.FindAllIndex(sample, -1) {
			data := slices.Concat(sample[:at[0]], []byte(n), sample[at[1]:])
			if got := entries(reflect.ValueOf(parse(data))); got > base+MaxGrowth {
				t.Errorf("with %q made %s: %d entries, sample's %d: a range counted out?", sample[at[0]:at[1]], n, got, base)
			}
		}
		if t.Failed() {
			return
		}
	}
	for _, data := range [][]byte{nil, []byte("\xef\xbb\xbf")} {
		parse(data)
	}
	for i := 1; i < 8; i++ {
		parse(sample[:len(sample)*i/8])
	}
}

var digits = regexp.MustCompile(`[0-9]+`)

// entries counts the elements of every slice, array and map reachable from
// v, through pointers, interfaces and struct fields.
func entries(v reflect.Value) int {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return 0
		}
		return entries(v.Elem())
	case reflect.Struct:
		n := 0
		for i := range v.NumField() {
			n += entries(v.Field(i))
		}
		return n
	case reflect.Slice, reflect.Array:
		n := v.Len()
		for i := range v.Len() {
			n += entries(v.Index(i))
		}
		return n
	case reflect.Map:
		n := v.Len()
		for it := v.MapRange(); it.Next(); {
			n += entries(it.Key()) + entries(it.Value())
		}
		return n
	}
	return 0
}
