package imdb

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseFixes(t *testing.T) {
	const file = `
# a comment
[tt0953916]   # Air Gear
imdb S1E6 = extra
IMDB s01e07-8 = Extra       # a range, any case
tvdb S2E5 = none
tvdb S2E6-7 = none
tvdb S2E8 = imdb S2E7
tvdb S0E1 = tt1234567
tvdb S2E6 = imdb S2E5       # a later line wins over S2E6 = none

[TT0000001]
tvdb S1E1 = none
[tt0000002]                 # no lines: left out
`
	got, problems := parseFixes([]byte(file))
	if len(problems) > 0 {
		t.Fatalf("problems: %q", problems)
	}
	want := Fixes{
		"tt0953916": {
			Extra: []Slot{{1, 6}, {1, 7}, {1, 8}},
			None:  []Slot{{2, 5}, {2, 7}},
			Pairs: []FixPair{{Slot: Slot{2, 8}, At: Slot{2, 7}}, {Slot: Slot{0, 1}, ID: "tt1234567"}, {Slot: Slot{2, 6}, At: Slot{2, 5}}},
		},
		"tt0000001": {None: []Slot{{1, 1}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestParseFixesProblems(t *testing.T) {
	const file = `tvdb S1E1 = none
[tt1]
imdb S1E6 extra
imdb S1E6 = none
tvdb S1E6 = extra
tvdb 1x6 = none
show S1E6 = none
tvdb S1E1-3 = imdb S1E1
tvdb S1E1 = imdb S1E1-2
tvdb S1E5-2 = none
tvdb S1E1-5000 = none
tvdb S1E1 = none
[nope]
tvdb S1E1 = none
[tt2
tvdb S1E1 = none
[tt1]
imdb S1E9223372036854775807 = extra
tvdb S1E9223372036854775800-9223372036854775807 = none
tvdb S100000E1 = none
tvdb S1E+5 = none
`
	got, problems := parseFixes([]byte(file))
	want := []string{
		"line 1: no [tt…] section above it",
		`line 3: no "=": a line looks like "imdb S1E6 = extra" or "tvdb S2E8 = imdb S2E7"`,
		`line 4: an imdb line ends in "= extra"`,
		`line 5: a tvdb line ends in "= none", "= imdb S1E6" or "= tt1234567"`,
		`line 6: "1x6" is no episode: write S1E6, or S1E6-9 for a range`,
		`line 7: "show": a line starts with "imdb" or "tvdb"`,
		`line 8: a range of TheTVDB's episodes can only be "= none"`,
		`line 9: "s1e1-2" is no single episode: write S1E6`,
		`line 10: "s1e5-2" is no episode: write S1E6, or S1E6-9 for a range`,
		`line 11: "s1e1-5000" is no episode: write S1E6, or S1E6-9 for a range`,
		"line 13: a section is an IMDb series id in brackets, like [tt0953916]: its lines are skipped",
		"line 15: a section is an IMDb series id in brackets, like [tt0953916]: its lines are skipped",
		`line 18: "s1e9223372036854775807" is no episode: write S1E6, or S1E6-9 for a range`,
		`line 19: "s1e9223372036854775800-9223372036854775807" is no episode: write S1E6, or S1E6-9 for a range`,
		`line 20: "s100000e1" is no episode: write S1E6, or S1E6-9 for a range`,
		`line 21: "s1e+5" is no episode: write S1E6, or S1E6-9 for a range`,
	}
	if strings.Join(problems, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems\n  %s\nwant\n  %s", strings.Join(problems, "\n  "), strings.Join(want, "\n  "))
	}
	if !reflect.DeepEqual(got, Fixes{"tt1": {None: []Slot{{1, 1}}}}) {
		t.Errorf("got %+v", got)
	}
}

// The file is written when missing, as the template, which corrects nothing,
// and never over the user's.
func TestLoadFixes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FixesFile)
	if f, err := LoadFixes(dir); f != nil || err != nil {
		t.Errorf("no file: %v, %v; want none", f, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(fixesTemplate) {
		t.Fatalf("template not written: %v", err)
	}
	if f, problems := parseFixes(data); len(f) > 0 || len(problems) > 0 {
		t.Errorf("the template parses to %v, %q: want nothing", f, problems)
	}
	if f, err := LoadFixes(dir); len(f) > 0 || err != nil {
		t.Errorf("template: %v, %v; want none", f, err)
	}

	const mine = "[tt1]\ntvdb S1E1 = none\n"
	if err := os.WriteFile(path, []byte(mine), 0o666); err != nil { //lint:allow writes: a test's own file
		t.Fatal(err)
	}
	if f, err := LoadFixes(dir); err != nil || !reflect.DeepEqual(f, Fixes{"tt1": {None: []Slot{{1, 1}}}}) {
		t.Errorf("got %v, %v", f, err)
	}
	if data, _ := os.ReadFile(path); string(data) != mine {
		t.Errorf("the user's file was overwritten: %q", data)
	}
}

// The template's examples, uncommented, are lines the parser takes.
func TestTemplateExamplesParse(t *testing.T) {
	var lines []string
	for _, l := range strings.Split(string(fixesTemplate), "\n") {
		l = strings.TrimPrefix(l, "#")
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "imdb S") || strings.HasPrefix(l, "tvdb S") || strings.HasPrefix(l, "[tt") {
			lines = append(lines, l)
		}
	}
	if len(lines) < 7 {
		t.Fatalf("only %d example lines found: %q", len(lines), lines)
	}
	if _, problems := parseFixes([]byte("[tt1]\n" + strings.Join(lines, "\n"))); len(problems) > 0 {
		t.Errorf("examples that don't parse: %q", problems)
	}
}

func TestStoreFix(t *testing.T) {
	var none *Store
	none.SetFixes(Fixes{"tt1": {}})
	if none.Fix("tt1") != nil {
		t.Error("a nil Store gave a fix")
	}
	s := StoreOf(nil)
	if s.Fix("tt1") != nil {
		t.Error("a fix before any was set")
	}
	f := &Fix{None: []Slot{{1, 1}}}
	s.SetFixes(Fixes{"tt1": f})
	if s.Fix("tt1") != f || s.Fix("tt2") != nil {
		t.Error("Fix doesn't give the set fixes")
	}
}

// TestMappingDocExample checks MAPPING.md's imdb-custom.conf example (its
// "IMDb episode scores" section) against the parser. Keep both in sync.
func TestMappingDocExample(t *testing.T) {
	got, problems := parseFixes([]byte(`[tt0953916]              # the IMDb series: the tt… in the address of its imdb.com page
imdb S1E6 = extra        # a recap only IMDb has
tvdb S2E5 = none         # an episode IMDb doesn't have
tvdb S2E8 = imdb S2E7    # the same episode, numbered differently
tvdb S0E1 = tt1234567    # a special, by its IMDb episode id
`))
	f := got["tt0953916"]
	if len(problems) > 0 || f == nil || len(f.Extra) != 1 || len(f.None) != 1 || len(f.Pairs) != 2 {
		t.Errorf("got %+v, problems %q", f, problems)
	}
}

// A byte order mark before the first section header is no part of it.
func TestParseFixesBOM(t *testing.T) {
	got, problems := parseFixes([]byte("\xef\xbb\xbf[tt1]\ntvdb S1E1 = none\n"))
	if len(problems) > 0 || !reflect.DeepEqual(got, Fixes{"tt1": {None: []Slot{{1, 1}}}}) {
		t.Errorf("got %v, problems %q", got, problems)
	}
}

// A file that can't be read is an error: the caller keeps what it had.
func TestLoadFixesUnreadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, FixesFile), 0o777); err != nil {
		t.Fatal(err)
	}
	if f, err := LoadFixes(dir); err == nil || f != nil {
		t.Errorf("a folder in its place: %v, %v; want an error", f, err)
	}
}
