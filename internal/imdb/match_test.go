package imdb

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The tests describe sequences in a small notation. Slots and IMDb episodes:
// "1x1-3" is season 1, episodes 1 to 3; "0x1" a special; "?2" two IMDb
// episodes without numbers (named u1, u2). An IMDb episode named SxN has the
// tconst "ttSxN" and the score S*100+N (u1: 9001); one listed in zero is
// given no rating. Anchors: "slot=episode", a "P" after it for Plex's.

func ep(season, number int) Episode {
	return Episode{ID: fmt.Sprintf("tt%dx%d", season, number), Season: season, Number: number, Score: float64(season*100 + number)}
}

func parseRange(t *testing.T, tok string) (season, from, to int) {
	t.Helper()
	s, rest, ok := strings.Cut(tok, "x")
	if !ok {
		t.Fatalf("bad token %q", tok)
	}
	a, b, isRange := strings.Cut(rest, "-")
	season, _ = strconv.Atoi(s)
	from, _ = strconv.Atoi(a)
	to = from
	if isRange {
		to, _ = strconv.Atoi(b)
	}
	return
}

func slotsOf(t *testing.T, s string) []Slot {
	var out []Slot
	for _, tok := range strings.Fields(s) {
		season, from, to := parseRange(t, tok)
		for n := from; n <= to; n++ {
			out = append(out, Slot{season, n})
		}
	}
	return out
}

func seriesOf(t *testing.T, s, unrated string) []Episode {
	var out []Episode
	var tail []Episode
	for _, tok := range strings.Fields(s) {
		if n, ok := strings.CutPrefix(tok, "?"); ok {
			count, _ := strconv.Atoi(n)
			for i := 1; i <= count; i++ {
				tail = append(tail, Episode{ID: fmt.Sprintf("ttu%d", i), Season: -1, Number: -1, Score: float64(9000 + i)})
			}
			continue
		}
		season, from, to := parseRange(t, tok)
		for n := from; n <= to; n++ {
			out = append(out, ep(season, n))
		}
	}
	for _, tok := range strings.Fields(unrated) {
		for i := range out {
			if out[i].ID == "tt"+tok {
				out[i].Score = 0
			}
		}
	}
	return NewIndex(nil, map[string][]Episode{"s": append(out, tail...)}).Episodes("s")
}

func anchorsOf(t *testing.T, s string) []Anchor {
	var out []Anchor
	for _, tok := range strings.Fields(s) {
		from := AnchorTVDB
		if c, ok := strings.CutSuffix(tok, "P"); ok {
			tok, from = c, AnchorPlex
		}
		l, r, _ := strings.Cut(tok, "=")
		season, n, _ := parseRange(t, l)
		out = append(out, Anchor{Slot{season, n}, "tt" + r, from})
	}
	return out
}

// name is what a result stands for in the tables: the episode whose score it
// carries ("-" for none), and how it was found.
func name(r Result) string {
	who := "-"
	switch {
	case r.Score >= 9000:
		who = "u" + strconv.Itoa(int(r.Score)-9000)
	case r.Score > 0:
		who = fmt.Sprintf("%dx%d", int(r.Score)/100, int(r.Score)%100)
	}
	return who + " " + r.How.String()
}

func TestMatch(t *testing.T) {
	const (
		tv    = "anchor (TheTVDB)"
		plex  = "anchor (Plex)"
		btw   = "between anchors"
		bySN  = "by season and number"
		order = "in order"
		gap   = "gap counts differ"
		seas  = "IMDb's seasons don't line up"
		spec  = "special without an IMDb id"
		none  = "IMDb has no rating"
	)
	for _, tc := range []struct {
		name                          string
		slots, series, unrated, ancho string
		want                          []string
	}{
		{"all anchored", "1x1-3", "2x1-3", "", "1x1=2x1 1x2=2x2 1x3=2x3",
			[]string{"2x1 " + tv, "2x2 " + tv, "2x3 " + tv}},
		{"anchored from Plex", "1x1-2", "1x1-2", "", "1x1=1x1P 1x2=1x2",
			[]string{"1x1 " + plex, "1x2 " + tv}},
		{"gap with the same counts pairs in order", "1x1-5", "2x1-5", "", "1x1=2x1 1x5=2x5",
			[]string{"2x1 " + tv, "2x2 " + btw, "2x3 " + btw, "2x4 " + btw, "2x5 " + tv}},
		{"gap with different counts gets none", "1x1-5", "2x1-6", "", "1x1=2x1 1x5=2x6",
			[]string{"2x1 " + tv, "- " + gap, "- " + gap, "- " + gap, "2x6 " + tv}},
		{"an empty gap on both sides is nothing", "1x1-2", "1x1-2", "", "1x1=1x1 1x2=1x2",
			[]string{"1x1 " + tv, "1x2 " + tv}},
		{"before and after the anchors, same counts", "1x1-5", "2x1-5", "", "1x3=2x3",
			[]string{"2x1 " + order, "2x2 " + order, "2x3 " + tv, "2x4 " + order, "2x5 " + order}},
		{"each open stretch has its own rule", "1x1-2 2x1-3", "1x1-3 2x1-3", "", "2x1=2x1",
			// before: 1x1-2 against 1x1-3 (extras at the end of the season); after: 2x2-3 against 2x2-3
			[]string{"1x1 " + bySN, "1x2 " + bySN, "2x1 " + tv, "2x2 " + order, "2x3 " + order}},
		{"anchors out of order: the longest run stays", "1x1-4", "1x1-4", "", "1x1=1x1 1x2=1x3 1x3=1x4 1x4=1x2",
			[]string{"1x1 " + tv, "1x3 " + tv, "1x4 " + tv, "- " + seas}},
		{"anchors where two longest runs differ: those go", "1x1-4", "1x1-4", "", "1x1=1x1 1x2=1x3 1x3=1x2 1x4=1x4",
			[]string{"1x1 " + tv, "1x2 " + btw, "1x3 " + btw, "1x4 " + tv}},
		{"a slot used by two anchors drops both", "1x1-3", "1x1-3", "", "1x1=1x1 1x2=1x2 1x2=1x3",
			// the dropped slot and the one after it are an open stretch again
			[]string{"1x1 " + tv, "1x2 " + order, "1x3 " + order}},
		{"a tconst used by two anchors drops both", "1x1-3", "1x1-3", "", "1x1=1x1 1x2=1x3 1x3=1x3",
			[]string{"1x1 " + tv, "1x2 " + order, "1x3 " + order}},
		{"an anchor on something not in the series is dropped", "1x1-3", "1x1-3", "", "1x1=9x9 1x2=1x2 7x7=1x3",
			[]string{"1x1 " + order, "1x2 " + tv, "1x3 " + order}},
		{"no anchor, same counts", "1x1-3", "5x1-3", "", "",
			[]string{"5x1 " + order, "5x2 " + order, "5x3 " + order}},
		{"Air Gear: 25 against 26, the extra at the season's end", "1x1-25 0x1", "1x1-26", "", "",
			append(rep("1x%d "+bySN, 25), "- "+spec)},
		{"Air Gear with Plex's anchor on the special", "1x1-25 0x1", "1x1-26", "", "0x1=1x26P",
			append(rep("1x%d "+order, 25), "1x26 "+plex)},
		{"two seasons, extras at the end of each", "1x1-2 2x1-2", "1x1-3 2x1-3", "", "",
			[]string{"1x1 " + bySN, "1x2 " + bySN, "2x1 " + bySN, "2x2 " + bySN}},
		{"an extra inside a season is no extra", "1x1-3 2x1", "1x1 1x3-5 2x1", "", "",
			[]string{"- " + seas, "- " + seas, "- " + seas, "- " + seas}},
		{"IMDb's extra in a season TheTVDB lacks", "1x1-2", "1x1-2 2x1", "", "1x1=1x1",
			[]string{"1x1 " + tv, "- " + seas}}, // after the anchor: 1x2 against 1x2 and 2x1
		{"IMDb in one long season", "1x1-3 2x1-3", "1x1-8", "", "",
			[]string{"1x1 " + order, "1x2 " + order, "1x3 " + order, "1x4 " + order, "1x5 " + order, "1x6 " + order}[:6]},
		{"one long season with fewer episodes than TheTVDB", "1x1-3 2x1-3", "1x1-4", "", "",
			rep("- "+seas, 6)},
		{"a special with an anchor and one without", "1x1-2 0x1 0x2", "1x1-3", "", "0x2=1x3",
			[]string{"1x1 " + order, "1x2 " + order, "- " + spec, "1x3 " + tv}},
		{"a special's anchor leaves the sequence", "1x1-2 0x1", "1x1-3", "", "0x1=1x2",
			// the sequence is 1x1, 1x3 against two slots
			[]string{"1x1 " + order, "1x3 " + order, "1x2 " + tv}},
		{"episodes without numbers: by exact id only", "1x1-2", "1x1-2 ?2", "", "1x2=u1",
			// 1x2 leaves TheTVDB's sequence; IMDb's 1x2 is then an extra at the end of season 1
			[]string{"1x1 " + bySN, "u1 " + tv}},
		{"episodes without numbers never match in order", "1x1-2", "1x1-2 ?2", "", "",
			[]string{"1x1 " + order, "1x2 " + order}},
		{"a rating of zero votes is no rating", "1x1-3", "1x1-3", "1x2", "",
			[]string{"1x1 " + order, "- " + none, "1x3 " + order}},
		{"an anchored episode without a rating", "1x1-2", "1x1-2", "1x1", "1x1=1x1",
			[]string{"- " + none, "1x2 " + order}},
		{"nothing on IMDb", "1x1-2 0x1", "", "", "",
			[]string{"- " + seas, "- " + seas, "- " + spec}},
		{"no slots", "", "1x1-2", "", "1x1=1x1", nil},
		{"two anchors that contradict each other are both dropped", "1x1-10", "1x1-10", "", "1x3=1x3 1x7=1x2",
			rep("1x%d "+order, 10)},
		{"IMDb's season 0 is not in the sequence", "1x1-3", "0x1 1x1-3", "", "",
			rep("1x%d "+order, 3)},
		{"IMDb's season 0 shifts nothing", "1x1-3", "0x1 1x1-2", "", "",
			rep("- "+seas, 3)},
		{"IMDb's episode 0 is not in the sequence", "1x1-3", "1x0 1x1-3", "", "",
			rep("1x%d "+order, 3)},
		{"the same single season on both sides: by season and number is final", "1x1-3", "1x1 1x3-5", "", "",
			rep("- "+seas, 3)},
		{"IMDb's leftovers in front of an anchor are no extras", "1x1-10", "1x1-11", "", "1x6=1x7",
			// IMDb's extra could be any of 1x1-7: before the anchor, nothing is sure
			append(rep("- "+seas, 5), "1x7 "+tv, "1x8 "+order, "1x9 "+order, "1x10 "+order, "1x11 "+order)},
		{"IMDb's leftovers after the last anchor are extras at the end", "1x1-10", "1x1-11", "", "1x5=1x5",
			append(rep("1x%d "+order, 4), "1x5 "+tv, "1x6 "+bySN, "1x7 "+bySN, "1x8 "+bySN, "1x9 "+bySN, "1x10 "+bySN)},
		{"the one-season rule skips nothing in front of an anchor", "1x1-2 2x1-2", "1x1-6", "", "2x2=1x6",
			append(rep("- "+seas, 3), "1x6 "+tv)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Match(slotsOf(t, tc.slots), seriesOf(t, tc.series, tc.unrated), anchorsOf(t, tc.ancho), nil)
			var names []string
			for _, r := range got {
				names = append(names, name(r))
			}
			if strings.Join(names, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(names, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// rep: n strings, "%d" in the pattern being the number 1..n.
func rep(pattern string, n int) []string {
	out := make([]string, n)
	for i := range out {
		if strings.Contains(pattern, "%d") {
			out[i] = fmt.Sprintf(pattern, i+1)
		} else {
			out[i] = pattern
		}
	}
	return out
}

func TestHowStrings(t *testing.T) {
	for how, want := range map[How]string{
		HowAnchorTVDB: "anchor (TheTVDB)", HowAnchorPlex: "anchor (Plex)", HowBetween: "between anchors",
		HowSeasonNumber: "by season and number", HowInOrder: "in order", NoGapCounts: "gap counts differ",
		NoSeasons: "IMDb's seasons don't line up", NoSpecialID: "special without an IMDb id", NoRating: "IMDb has no rating",
		HowAnchorFile: "anchor (imdb-custom.conf)", NoFile: "set in imdb-custom.conf",
	} {
		if how.String() != want {
			t.Errorf("%d: %q, want %q", how, how.String(), want)
		}
	}
}

// Match runs in every show build, under an allocation budget.
func TestMatchAllocations(t *testing.T) {
	slots := slotsOf(t, "1x1-25")
	series := seriesOf(t, "1x1-25", "")
	anchors := anchorsOf(t, "1x1=1x1 1x13=1x13 1x25=1x25")
	var sink []Result
	n := testing.AllocsPerRun(100, func() { sink = Match(slots, series, anchors, nil) })
	t.Logf("Match of 25 episodes with 3 anchors: %v allocations", n)
	if n > 4 {
		t.Errorf("%v allocations, want at most 4", n)
	}
	if len(sink) != 25 {
		t.Fatal("no result")
	}
}

// The user's corrections (FixesFile) in Match.
func TestMatchFix(t *testing.T) {
	const (
		tv    = "anchor (TheTVDB)"
		file  = "anchor (imdb-custom.conf)"
		btw   = "between anchors"
		order = "in order"
		gap   = "gap counts differ"
		seas  = "IMDb's seasons don't line up"
		set   = "set in imdb-custom.conf"
	)
	for _, tc := range []struct {
		name                 string
		slots, series, ancho string
		fix                  Fix
		want                 []string
	}{
		{"a recap only IMDb has, between anchors", "1x1-8", "1x1-9", "1x1=1x1 1x8=1x9", Fix{Extra: []Slot{{1, 4}}},
			[]string{"1x1 " + tv, "1x2 " + btw, "1x3 " + btw, "1x5 " + btw, "1x6 " + btw, "1x7 " + btw, "1x8 " + btw, "1x9 " + tv}},
		{"without the fix, that gap is lost", "1x1-8", "1x1-9", "1x1=1x1 1x8=1x9", Fix{},
			append(append([]string{"1x1 " + tv}, rep("- "+gap, 6)...), "1x9 "+tv)},
		{"a recap only IMDb has, no anchors", "1x1-4 2x1", "1x1-5 2x1", "", Fix{Extra: []Slot{{1, 2}}},
			[]string{"1x1 " + order, "1x3 " + order, "1x4 " + order, "1x5 " + order, "2x1 " + order}},
		{"an episode only TheTVDB has", "1x1-4", "1x1-3", "", Fix{None: []Slot{{1, 3}}},
			[]string{"1x1 " + order, "1x2 " + order, "- " + set, "1x3 " + order}},
		{"none drops TheTVDB's anchor on it", "1x1-3", "1x1-3", "1x2=1x2", Fix{None: []Slot{{1, 2}}},
			// two against IMDb's three, the extra not at the end: nothing pairs
			[]string{"- " + seas, "- " + set, "- " + seas}},
		{"none on one side and extra on the other", "1x1-3", "1x1-3", "1x2=1x2", Fix{None: []Slot{{1, 2}}, Extra: []Slot{{1, 2}}},
			[]string{"1x1 " + order, "- " + set, "1x3 " + order}},
		{"a pair wins over TheTVDB's anchor on the same episode", "1x1-3", "1x1-3", "1x2=1x3",
			Fix{Pairs: []FixPair{{Slot: Slot{1, 2}, At: Slot{1, 2}}}},
			[]string{"1x1 " + order, "1x2 " + file, "1x3 " + order}},
		{"a pair wins over an anchor out of order with it", "1x1-4", "1x1-4", "1x1=1x3",
			Fix{Pairs: []FixPair{{Slot: Slot{1, 3}, ID: "tt1x3"}}},
			[]string{"1x1 " + order, "1x2 " + order, "1x3 " + file, "1x4 " + order}},
		{"a pair to a special, by id", "0x1 1x1-2", "1x1-2 ?1", "", Fix{Pairs: []FixPair{{Slot: Slot{0, 1}, ID: "ttu1"}}},
			[]string{"u1 " + file, "1x1 " + order, "1x2 " + order}},
		{"a pair to an episode IMDb doesn't have is left out", "1x1-2", "1x1-2", "",
			Fix{Pairs: []FixPair{{Slot: Slot{1, 1}, At: Slot{9, 9}}}},
			[]string{"1x1 " + order, "1x2 " + order}},
		{"a pair to an id IMDb doesn't have leaves TheTVDB's anchor", "1x1-3", "1x1-4", "1x2=1x3",
			Fix{Pairs: []FixPair{{Slot: Slot{1, 2}, ID: "tt9999999"}}},
			[]string{"- " + seas, "1x3 " + tv, "1x4 " + order}},
		{"a pair from an episode not in the match leaves the anchors", "1x1-2", "1x1-3", "1x2=1x3",
			Fix{Pairs: []FixPair{{Slot: Slot{1, 9}, At: Slot{1, 3}}}},
			[]string{"- " + seas, "1x3 " + tv}},
		{"a regular episode's pair to an extra is left out", "1x1-2", "1x1-3", "1x1=1x1",
			Fix{Extra: []Slot{{1, 2}}, Pairs: []FixPair{{Slot: Slot{1, 1}, At: Slot{1, 2}}}},
			[]string{"1x1 " + tv, "1x3 " + order}},
		{"a special's pair to an extra scores it", "0x1 1x1-2", "1x1-3", "",
			Fix{Extra: []Slot{{1, 2}}, Pairs: []FixPair{{Slot: Slot{0, 1}, At: Slot{1, 2}}}},
			[]string{"1x2 " + file, "1x1 " + order, "1x3 " + order}},
		{"none goes before duplicates are counted", "1x1-3", "1x1-3", "1x2=1x2 1x3=1x2P", Fix{None: []Slot{{1, 2}}},
			// TheTVDB's anchor on 1x2 goes with none; Plex's, on the same IMDb episode, stays
			[]string{"1x1 " + order, "- " + set, "1x2 anchor (Plex)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Match(slotsOf(t, tc.slots), seriesOf(t, tc.series, ""), anchorsOf(t, tc.ancho), &tc.fix)
			var names []string
			for _, r := range got {
				names = append(names, name(r))
			}
			if strings.Join(names, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(names, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// Each result names the IMDb episode it was matched with, a rating or not.
func TestMatchAt(t *testing.T) {
	got := Match(slotsOf(t, "1x1-2 0x1"), seriesOf(t, "1x1-2 ?1", "1x2"), anchorsOf(t, "0x1=u1"), nil)
	want := []Result{{101, HowInOrder, Slot{1, 1}}, {0, NoRating, Slot{1, 2}}, {9001, HowAnchorTVDB, Slot{}}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A fix costs one allocation: its anchors.
func TestMatchFixAllocations(t *testing.T) {
	slots := slotsOf(t, "1x1-25")
	series := seriesOf(t, "1x1-26", "")
	anchors := anchorsOf(t, "1x1=1x1 1x25=1x26")
	fix := &Fix{Extra: []Slot{{1, 13}}, None: []Slot{{1, 20}}}
	without := testing.AllocsPerRun(100, func() { Match(slots, series, anchors, nil) })
	with := testing.AllocsPerRun(100, func() { Match(slots, series, anchors, fix) })
	if with > without+1 {
		t.Errorf("%v allocations with extra and none, %v without", with, without)
	}
}
