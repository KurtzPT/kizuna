package imdb

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"kizuna/internal/fetch"
)

// FixesFile is the user's corrections for IMDb's episode scores, in the data
// folder. Kizuna writes fixesTemplate there when it is missing.
const FixesFile = "imdb-custom.conf"

//go:embed imdb-custom.conf
var fixesTemplate []byte

// Fix is FixesFile's section for one IMDb series: what Match can't work out
// alone. Slots are TheTVDB's, except Extra's and a pair's At, which are
// IMDb's.
type Fix struct {
	Extra []Slot    // IMDb's episodes TheTVDB doesn't have: left out of IMDb's order
	None  []Slot    // TheTVDB's episodes IMDb doesn't have: left out of TheTVDB's order, no score
	Pairs []FixPair // TheTVDB's episodes and the IMDb episode each one is
}

// FixPair says TheTVDB's episode Slot is IMDb's episode ID or, with ID "",
// the IMDb episode numbered At.
type FixPair struct {
	Slot Slot
	ID   string
	At   Slot
}

// Fixes is FixesFile, by IMDb series id.
type Fixes map[string]*Fix

// maxRange bounds a range's length, so a typo like S1E1-100000 can't build a
// huge list. maxNumber bounds a season or episode number, so counting
// through a range never overflows.
const (
	maxRange  = 1000
	maxNumber = 99999
)

// LoadFixes reads dataDir's FixesFile, after writing the commented template
// there when the file doesn't exist. A line that doesn't parse is logged and
// skipped; the others apply. A file that exists but can't be read is an
// error, logged here: the caller keeps the corrections it has.
func LoadFixes(dataDir string) (Fixes, error) {
	path := filepath.Join(dataDir, FixesFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := fetch.WriteFile(path, fixesTemplate); err != nil {
			slog.Warn("IMDb corrections: the example file can't be written", "file", FixesFile, "err", err)
		}
		return nil, nil
	}
	if err != nil {
		slog.Warn("IMDb corrections: the file can't be read; the corrections read before stay", "file", FixesFile, "err", err)
		return nil, err
	}
	fixes, problems := parseFixes(data)
	for _, p := range problems {
		slog.Warn("IMDb corrections: line skipped", "file", FixesFile, "problem", p)
	}
	if len(fixes) > 0 {
		slog.Info("IMDb corrections loaded", "file", FixesFile, "series", len(fixes))
	}
	return fixes, nil
}

// parseFixes parses FixesFile. problems name each line skipped, and why. A
// byte order mark, which Windows editors may write, is no part of line 1.
func parseFixes(data []byte) (fixes Fixes, problems []string) {
	fixes = Fixes{}
	var cur *Fix
	skipSection := false
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	for n, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		bad := func(why string) { problems = append(problems, fmt.Sprintf("line %d: %s", n+1, why)) }
		if rest, ok := strings.CutPrefix(line, "["); ok {
			id, closed := strings.CutSuffix(rest, "]")
			id = strings.ToLower(strings.TrimSpace(id))
			if !closed || !isTconst(id) {
				cur, skipSection = nil, true
				bad("a section is an IMDb series id in brackets, like [tt0953916]: its lines are skipped")
				continue
			}
			if cur, skipSection = fixes[id], false; cur == nil {
				cur = &Fix{}
				fixes[id] = cur
			}
			continue
		}
		switch {
		case skipSection:
		case cur == nil:
			bad("no [tt…] section above it")
		default:
			if why := cur.add(line); why != "" {
				bad(why)
			}
		}
	}
	for id, f := range fixes {
		if len(f.Extra)+len(f.None)+len(f.Pairs) == 0 {
			delete(fixes, id)
		}
	}
	return fixes, problems
}

// add adds one line of a section. It returns why the line is skipped, or "".
// A TheTVDB episode named again takes the later line.
func (f *Fix) add(line string) string {
	left, right, ok := strings.Cut(line, "=")
	if !ok {
		return `no "=": a line looks like "imdb S1E6 = extra" or "tvdb S2E8 = imdb S2E7"`
	}
	l, r := strings.Fields(strings.ToLower(left)), strings.Fields(strings.ToLower(right))
	if len(l) != 2 {
		return `before "=": "imdb" or "tvdb" and an episode, like "tvdb S2E8"`
	}
	from, to, ok := parseEpisodes(l[1])
	if !ok {
		return fmt.Sprintf("%q is no episode: write S1E6, or S1E6-9 for a range", l[1])
	}
	switch l[0] {
	case "imdb":
		if len(r) != 1 || r[0] != "extra" {
			return `an imdb line ends in "= extra"`
		}
		for n := from.Number; n <= to; n++ {
			if sl := (Slot{from.Season, n}); !slices.Contains(f.Extra, sl) {
				f.Extra = append(f.Extra, sl)
			}
		}
	case "tvdb":
		switch {
		case len(r) == 1 && r[0] == "none":
			for n := from.Number; n <= to; n++ {
				f.forget(Slot{from.Season, n})
				f.None = append(f.None, Slot{from.Season, n})
			}
		case to != from.Number:
			return `a range of TheTVDB's episodes can only be "= none"`
		case len(r) == 1 && isTconst(r[0]):
			f.forget(from)
			f.Pairs = append(f.Pairs, FixPair{Slot: from, ID: r[0]})
		case len(r) == 2 && r[0] == "imdb":
			at, last, ok := parseEpisodes(r[1])
			if !ok || last != at.Number {
				return fmt.Sprintf("%q is no single episode: write S1E6", r[1])
			}
			f.forget(from)
			f.Pairs = append(f.Pairs, FixPair{Slot: from, At: at})
		default:
			return `a tvdb line ends in "= none", "= imdb S1E6" or "= tt1234567"`
		}
	default:
		return fmt.Sprintf(`%q: a line starts with "imdb" or "tvdb"`, l[0])
	}
	return ""
}

// forget drops what an earlier line said about TheTVDB's episode sl.
func (f *Fix) forget(sl Slot) {
	f.None = slices.DeleteFunc(f.None, func(s Slot) bool { return s == sl })
	f.Pairs = slices.DeleteFunc(f.Pairs, func(p FixPair) bool { return p.Slot == sl })
}

// parseEpisodes parses "s1e6" or the range "s1e6-9" (lower case): the first
// episode, and the last one's number.
func parseEpisodes(s string) (first Slot, last int, ok bool) {
	rest, ok := strings.CutPrefix(s, "s")
	if !ok {
		return Slot{}, 0, false
	}
	season, rest, ok := strings.Cut(rest, "e")
	if !ok {
		return Slot{}, 0, false
	}
	a, b, isRange := strings.Cut(rest, "-")
	if !isRange {
		b = a
	}
	if first.Season, ok = fixNumber(season); !ok {
		return Slot{}, 0, false
	}
	if first.Number, ok = fixNumber(a); !ok {
		return Slot{}, 0, false
	}
	if last, ok = fixNumber(b); !ok || last < first.Number || last-first.Number >= maxRange {
		return Slot{}, 0, false
	}
	return first, last, true
}

// fixNumber parses a season or episode number: digits, at most maxNumber.
func fixNumber(s string) (int, bool) {
	if s == "" || len(s) > len(strconv.Itoa(maxNumber)) || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, _ := strconv.Atoi(s)
	return n, n <= maxNumber
}

func isTconst(s string) bool {
	digits, ok := strings.CutPrefix(s, "tt")
	return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
}
