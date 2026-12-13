package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"kizuna/internal/anidb"
	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
)

// walkCase is TheTVDB 500 with S1E1-8 (ids 101-108) and S2E1-2 (201, 202),
// which IMDb lists as one season of eleven with a recap as its third
// episode: TheTVDB's S1E3 is IMDb's S1E4, its S2E1 IMDb's S1E10. AniDB 200
// is TheTVDB's season 2. records: the TheTVDB episodes whose record names an
// IMDb episode, and which (IMDb's episode number in its season 1).
type walkCase struct {
	records map[int]int
	undated []int          // TheTVDB episodes without an air date
	fix     *imdb.Fix      // imdb-custom.conf's section for the series
	own     bool           // AniDB 200 has an IMDb title of its own
	drop    func(int) bool // records that get no answer
}

func (c walkCase) provider(t *testing.T) (*Provider, *fakeNet) {
	t.Helper()
	var eps []string
	for i := 1; i <= 10; i++ {
		id, season, n := 100+i, 1, i
		if i > 8 {
			id, season, n = 200+i-8, 2, i-8
		}
		aired := `"aired":"2024-01-01",`
		if slices.Contains(c.undated, id) {
			aired = `"aired":"",`
		}
		eps = append(eps, fmt.Sprintf(`{"id":%d,%s"seasonNumber":%d,"number":%d}`, id, aired, season, n))
	}
	list := `{"data":{"episodes":[` + strings.Join(eps, ",") + `]},"links":{"next":null}}`
	answer := func(path string, q map[string][]string) (int, string) {
		switch {
		case path == "api.anidb.net/httpapi" && strings.Join(q["aid"], "") == "200":
			return 200, `<anime id="200"><type>TV Series</type><enddate>2010-01-01</enddate><titles><title type="main" xml:lang="x-jat">Kizuna Two</title></titles><episodes>
<episode><epno type="1">1</epno><title xml:lang="en">Two One</title></episode>
<episode><epno type="1">2</epno><title xml:lang="en">Two Two</title></episode></episodes></anime>`
		case path == "api4.thetvdb.com/v4/series/500/episodes/official/eng":
			return 200, list
		}
		return testSeries(path, q)
	}
	var series []imdb.Episode
	for n := 1; n <= 11; n++ {
		series = append(series, imdb.Episode{ID: fmt.Sprintf("tt5%02d", n), Season: 1, Number: n, Score: float64(n) / 2})
	}
	idx := imdb.NewIndex(nil, map[string][]imdb.Episode{imdbSeries: series, "tt600": {{ID: "tt601", Season: 1, Number: 1, Score: 8}}})
	ids := map[int]string{}
	for id, n := range c.records {
		ids[id] = fmt.Sprintf("tt5%02d", n)
	}
	p, net := imdbProvider(t, idx, withIMDbRecords(ids, answer))
	if c.drop != nil {
		net.drop = func(path string, _ map[string][]string) bool {
			var id int
			_, err := fmt.Sscanf(strings.TrimPrefix(path, tvdbEpisodeRecords), "%d/extended", &id)
			return err == nil && c.drop(id)
		}
	}
	p.titles.SetForTest(map[int][]anidb.Title{100: {{Type: "main", Lang: "x-jat", Text: "Kizuna Test"}},
		200: {{Type: "main", Lang: "x-jat", Text: "Kizuna Two"}}})
	own := imdbSeries
	if c.own {
		own = "tt600"
	}
	p.lists.SetForTest(map[int]mapping.Entry{
		100: {AID: 100, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true}, IMDB: imdbSeries},
		200: {AID: 200, TVDB: mapping.Placement{ID: 500, Season: 2, Mapped: true}, IMDB: own},
	})
	if c.fix != nil {
		p.imdb.SetFixes(imdb.Fixes{imdbSeries: c.fix})
	}
	return p, net
}

// walkedRecords: the records of season 1 asked for, by TheTVDB id.
func walkedRecords(net *fakeNet) []int {
	var got []int
	for id := 101; id <= 108; id++ {
		if net.count(fmt.Sprintf("%s%d/extended", tvdbEpisodeRecords, id)) > 0 {
			got = append(got, id)
		}
	}
	return got
}

// A later /anidb entry whose first episode has no IMDb id gets its score
// through the record of the episode before it, and only that record is
// asked. Without it, the stretch back to the series' start holds the recap:
// no score.
func TestIMDbAnchorWalk(t *testing.T) {
	for _, c := range []struct {
		name   string
		c      walkCase
		asked  []int
		scores map[string]string
	}{
		{"the record before the entry", walkCase{records: map[int]int{108: 9, 202: 11}},
			[]int{108}, map[string]string{"S01E01": "imdb 5", "S01E02": "imdb 5.5"}},
		{"up to five records, the nearest first", walkCase{records: map[int]int{103: 4, 202: 11}},
			[]int{104, 105, 106, 107, 108}, map[string]string{"S01E01": "", "S01E02": "imdb 5.5"}},
		{"an edge episode with an IMDb id walks nothing", walkCase{records: map[int]int{108: 9, 201: 10, 202: 11}},
			nil, map[string]string{"S01E01": "imdb 5", "S01E02": "imdb 5.5"}},
		{"no IMDb id in the entry's records: nothing walked", walkCase{records: map[int]int{108: 9}},
			nil, nil},
		{"an IMDb title of its own walks nothing", walkCase{records: map[int]int{108: 9, 202: 11}, own: true},
			nil, nil},
		{"an undated edge episode is still the edge", walkCase{records: map[int]int{108: 9, 202: 11}, undated: []int{201}},
			[]int{108}, map[string]string{"S01E01": "imdb 5", "S01E02": "imdb 5.5"}},
		{"an undated neighbour is still walked", walkCase{records: map[int]int{108: 9, 202: 11}, undated: []int{108}},
			[]int{108}, map[string]string{"S01E01": "imdb 5", "S01E02": "imdb 5.5"}},
		{"none on the edge episode walks past its id", walkCase{records: map[int]int{108: 9, 201: 10, 202: 11},
			fix: &imdb.Fix{None: []imdb.Slot{{Season: 2, Number: 1}}}},
			[]int{108}, map[string]string{"S01E01": "", "S01E02": "imdb 5.5"}},
		{"a pair on the edge episode walks nothing", walkCase{records: map[int]int{108: 9, 202: 11},
			fix: &imdb.Fix{Pairs: []imdb.FixPair{{Slot: imdb.Slot{Season: 2, Number: 1}, ID: "tt510"}}}},
			nil, map[string]string{"S01E01": "imdb 5", "S01E02": "imdb 5.5"}},
		{"a pair to no episode of the series doesn't stop the walk", walkCase{records: map[int]int{107: 8, 202: 11},
			fix: &imdb.Fix{Pairs: []imdb.FixPair{{Slot: imdb.Slot{Season: 1, Number: 8}, ID: "tt999"}}}},
			[]int{104, 105, 106, 107, 108}, map[string]string{"S01E01": "imdb 5"}},
		{"the entry's records still on their way: nothing walked", walkCase{records: map[int]int{108: 9, 202: 11},
			drop: func(id int) bool { return id == 201 }},
			nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, net := c.c.provider(t)
			_, _, episodes := servedScores(t, p, "anidb", "anidb-200")
			if got := walkedRecords(net); !slices.Equal(got, c.asked) {
				t.Errorf("records asked %v, want %v", got, c.asked)
			}
			for ep, want := range c.scores {
				if episodes[ep] != want {
					t.Errorf("%s carries %q, want %q", ep, episodes[ep], want)
				}
			}
		})
	}
}

// A record still on its way leaves the build incomplete, rebuilt soon.
func TestIMDbAnchorWalkPending(t *testing.T) {
	p, _ := walkCase{records: map[int]int{202: 11}, drop: func(id int) bool { return id == 108 }}.provider(t)
	s, err := p.buildShow(context.Background(), "anidb-200")
	if err != nil || s.Complete {
		t.Errorf("built %v, complete %v: want incomplete", err, s != nil && s.Complete)
	}
}
