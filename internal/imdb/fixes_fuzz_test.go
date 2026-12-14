package imdb

import "testing"

// FuzzParseFixes: any file parses without a panic, every section kept has a
// line, and no range builds more than maxRange episodes.
func FuzzParseFixes(f *testing.F) {
	f.Add(fixesTemplate)
	f.Add([]byte("[tt1]\nimdb S1E6-8 = extra\ntvdb S2E5-6 = none\ntvdb S2E8 = imdb S2E7\ntvdb S0E1 = tt2\n"))
	// A range ending at the largest int: it must be refused, not counted through.
	f.Add([]byte("[tt1]\ntvdb S1E0-9223372036854775807 = none\n"))
	f.Add([]byte("[tt1\n]\n[tt]\ntvdb = none\n= extra\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		fixes, _ := parseFixes(data)
		for id, fx := range fixes {
			if !isTconst(id) {
				t.Errorf("section %q is no IMDb id", id)
			}
			if len(fx.Extra)+len(fx.None)+len(fx.Pairs) == 0 {
				t.Errorf("section %q kept without a line", id)
			}
			if lines := len(data) + 1; len(fx.Extra)+len(fx.None) > lines*maxRange {
				t.Errorf("section %q: %d episodes from %d lines", id, len(fx.Extra)+len(fx.None), lines)
			}
		}
	})
}
