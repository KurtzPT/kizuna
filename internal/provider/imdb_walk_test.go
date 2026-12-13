package provider

import (
	"strings"
	"testing"

	"kizuna/internal/anidb"
	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
)

// walkSeries is TheTVDB 500 with two seasons, S1E1-3 (11, 12, 15) and
// S2E1-2 (13, 16), which IMDb lists as one season of six with a recap as its
// third episode. AniDB 200 is TheTVDB's season 2, its two episodes. Only
// TheTVDB's records of 15 (IMDb's S1E4) and 16 (S1E6) name an IMDb episode.
func walkSeries(t *testing.T) (*Provider, *fakeNet) {
	t.Helper()
	answer := func(path string, q map[string][]string) (int, string) {
		switch {
		case path == "api.anidb.net/httpapi" && strings.Join(q["aid"], "") == "200":
			return 200, `<anime id="200"><type>TV Series</type><enddate>2010-01-01</enddate><titles><title type="main" xml:lang="x-jat">Kizuna Two</title></titles><episodes>
<episode><epno type="1">1</epno><title xml:lang="en">Two One</title></episode>
<episode><epno type="1">2</epno><title xml:lang="en">Two Two</title></episode></episodes></anime>`
		case path == "api4.thetvdb.com/v4/series/500/episodes/official/eng":
			return 200, `{"data":{"episodes":[
				{"id":11,"seasonNumber":1,"number":1},{"id":12,"seasonNumber":1,"number":2},{"id":15,"seasonNumber":1,"number":3},
				{"id":13,"seasonNumber":2,"number":1},{"id":16,"seasonNumber":2,"number":2}]},"links":{"next":null}}`
		}
		return testSeries(path, q)
	}
	idx := imdb.NewIndex(nil, map[string][]imdb.Episode{imdbSeries: {
		{ID: "tt501", Season: 1, Number: 1, Score: 1}, {ID: "tt502", Season: 1, Number: 2, Score: 2},
		{ID: "tt50r", Season: 1, Number: 3, Score: 9.9}, {ID: "tt503", Season: 1, Number: 4, Score: 3},
		{ID: "tt505", Season: 1, Number: 5, Score: 4}, {ID: "tt506", Season: 1, Number: 6, Score: 5},
	}})
	p, net := imdbProvider(t, idx, withIMDbRecords(map[int]string{15: "tt503", 16: "tt506"}, answer))
	p.titles.SetForTest(map[int][]anidb.Title{100: {{Type: "main", Lang: "x-jat", Text: "Kizuna Test"}},
		200: {{Type: "main", Lang: "x-jat", Text: "Kizuna Two"}}})
	p.lists.SetForTest(map[int]mapping.Entry{
		100: {AID: 100, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true}, IMDB: imdbSeries},
		200: {AID: 200, TVDB: mapping.Placement{ID: 500, Season: 2, Mapped: true}, IMDB: imdbSeries},
	})
	return p, net
}

// A later /anidb entry whose first episode has no IMDb id of its own gets
// its score through the record of the episode before it, fetched for that:
// the one record, not the series'.
func TestIMDbAnchorWalk(t *testing.T) {
	p, net := walkSeries(t)
	_, _, episodes := servedScores(t, p, "anidb", "anidb-200")
	if episodes["S01E01"] != "imdb 4" || episodes["S01E02"] != "imdb 5" {
		t.Errorf("anidb-200 carries %v, want S01E01 imdb 4 (IMDb's S1E5), S01E02 imdb 5", episodes)
	}
	net.mu.Lock()
	defer net.mu.Unlock()
	if net.hits[tvdbEpisodeRecords+"15/extended"] != 1 {
		t.Errorf("the record before the entry was asked %d times, want 1", net.hits[tvdbEpisodeRecords+"15/extended"])
	}
	for _, id := range []string{"11", "12"} {
		if n := net.hits[tvdbEpisodeRecords+id+"/extended"]; n > 0 {
			t.Errorf("record %s asked %d times: the walk goes on after an IMDb id", id, n)
		}
	}
}
