package provider

import (
	"context"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"kizuna/internal/anidb"
	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
	"kizuna/internal/report"
	"kizuna/internal/sources"
)

// IMDb's scores (SCORE_SOURCES' imdb), from an index the test hands the
// provider: IMDb's series tt500 is testSeries' TheTVDB 500. Its episodes
// are tt501 (S1E1), tt502 (S1E2), tt503 (S2E1) and tt504, which IMDb gives
// no numbers (the special). TheTVDB's records name tt501 for episode 11 and
// tt504 for the special, 14: the anchors. The files themselves are the imdb
// package's tests.

const (
	tvdbEpisodeRecords = "api4.thetvdb.com/v4/episodes/"
	imdbSeries         = "tt500"
)

// imdbTestIndex is what IMDb's files hold for the tests.
func imdbTestIndex() *imdb.Index {
	return imdb.NewIndex(
		map[string]float64{imdbSeries: 8.1, "tt900": 8.44, "tt600": 7.9},
		map[string][]imdb.Episode{
			imdbSeries: {
				{ID: "tt501", Season: 1, Number: 1, Score: 7.5},
				{ID: "tt502", Season: 1, Number: 2, Score: 6.84},
				{ID: "tt503", Season: 2, Number: 1, Score: 9},
				{ID: "tt504", Season: -1, Number: -1, Score: 7.2},
			},
			"tt600": {{ID: "tt601", Season: 1, Number: 1, Score: 8.8}},
		})
}

// withIMDbRecords answers TheTVDB's episode records with an IMDb id for the
// episodes in ids (TheTVDB episode id -> tconst); the others go to next.
func withIMDbRecords(ids map[int]string, next func(string, map[string][]string) (int, string)) func(string, map[string][]string) (int, string) {
	return func(path string, q map[string][]string) (int, string) {
		if rest, ok := strings.CutPrefix(path, tvdbEpisodeRecords); ok {
			var id int
			if _, err := fmt.Sscanf(rest, "%d/extended", &id); err == nil && ids[id] != "" {
				return 200, fmt.Sprintf(`{"data":{"characters":[{"personName":"TVDB Director","peopleType":"Director"}],
					"remoteIds":[{"id":"1","sourceName":"TheMovieDB.com"},{"id":%q,"sourceName":"IMDB"}]}}`, ids[id])
			}
		}
		return next(path, q)
	}
}

// imdbProvider is a provider on answer with IMDb's index idx (nil: none yet)
// and the default lists, whose AniDB 100 is IMDb's tt500.
func imdbProvider(t *testing.T, idx *imdb.Index, answer func(string, map[string][]string) (int, string)) (*Provider, *fakeNet) {
	t.Helper()
	defaultLists(t)
	net := &fakeNet{answer: answer}
	p := newTestProvider(t, net)
	p.lists.SetForTest(map[int]mapping.Entry{100: {AID: 100, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true},
		TMDB: mapping.Placement{ID: 77}, IMDB: imdbSeries}})
	p.imdb = imdb.New(nil, false)
	p.imdb.SetForTest(idx)
	return p, net
}

var testAnchors = map[int]string{11: "tt501", 14: "tt504"}

// Every episode IMDb rates carries its score, found by an anchor or by order
// between and after the anchors, next to TheMovieDb's. The show carries
// IMDb's score of the title. A special has one only through its anchor. In
// both modes, with the show still complete.
func TestIMDbScoresServed(t *testing.T) {
	for _, root := range []string{"tvdb-500", "anidb-100"} {
		mode, _, _ := strings.Cut(root, "-")
		p, _ := imdbProvider(t, imdbTestIndex(), withIMDbRecords(testAnchors, testSeries))
		show, _, episodes := servedScores(t, p, mode, root)
		if want := "themoviedb 7.7, imdb 8.1"; show != want {
			t.Errorf("%s: show carries %q, want %q", root, show, want)
		}
		want := map[string]string{"S01E01": "themoviedb 8, imdb 7.5", "S01E02": "themoviedb 6.3, imdb 6.8"}
		if mode == "tvdb" {
			want["S02E03"], want["S00E01"] = "themoviedb 9, imdb 9", "imdb 7.2"
		}
		if !maps.Equal(episodes, want) {
			t.Errorf("%s: episodes carry %v, want %v", root, episodes, want)
		}
		s, err := p.buildShow(context.Background(), root)
		if err != nil || !s.Complete {
			t.Errorf("%s: built %v, complete %v; want complete", root, err, s != nil && s.Complete)
		}
	}
}

// audienceRating is IMDb's score when there is one, TheMovieDb's otherwise.
func TestIMDbScoreIsTheAudienceRating(t *testing.T) {
	p, _ := imdbProvider(t, imdbTestIndex(), withIMDbRecords(testAnchors, testSeries))
	c, _ := getContainer(t, p, "/tvdb/library/metadata/tvdb-500/grandchildren", nil)
	for _, it := range c.MediaContainer.Metadata {
		if *it.ParentIndex == 1 && *it.Index == 1 && (it.AudienceRating != 7.5 || it.AudienceRatingImage != "imdb://image.rating") {
			t.Errorf("S01E01 audienceRating %v %q, want IMDb's 7.5", it.AudienceRating, it.AudienceRatingImage)
		}
	}
}

// Without imdb in SCORE_SOURCES an index changes nothing: no IMDb score on
// the show or an episode, and TheTVDB's records are not asked for its sake
// (with tvdb out of the crew sources they aren't asked at all). With no
// index yet it is the same, and the show is complete: IMDb waiting for its
// first download must not make every show rebuild every 2 minutes.
func TestIMDbNeedsListingAndAnIndex(t *testing.T) {
	for _, c := range []struct {
		name    string
		list    string
		idx     *imdb.Index
		records bool // TheTVDB's records are asked for
	}{
		{"not listed", "tmdb", imdbTestIndex(), false},
		{"no index yet", "tmdb,imdb", nil, false},
		{"listed, an index", "tmdb,imdb", imdbTestIndex(), true},
	} {
		for _, root := range []string{"tvdb-500", "anidb-100"} {
			mode, _, _ := strings.Cut(root, "-")
			p, net := imdbProvider(t, c.idx, withIMDbRecords(testAnchors, testSeries))
			t.Setenv("SCORE_SOURCES", c.list)
			p.cfg.ScoreSources = scoreListOf(c.list)
			p.cfg.EpisodeCrewSources = []string{"tmdb"} // tvdb is not first (nor listed): no record for crew
			show, _, episodes := servedScores(t, p, mode, root)
			hasIMDb := strings.Contains(show+episodes["S01E01"], "imdb")
			if hasIMDb != (c.list == "tmdb,imdb" && c.idx != nil) {
				t.Errorf("%s, %s: show %q, S01E01 %q: IMDb's score present %v", c.name, root, show, episodes["S01E01"], hasIMDb)
			}
			if got := asked(net, tvdbEpisodeRecords) > 0; got != c.records {
				t.Errorf("%s, %s: TheTVDB's episode records asked %v, want %v", c.name, root, got, c.records)
			}
			s, err := p.buildShow(context.Background(), root)
			if err != nil || !s.Complete {
				t.Errorf("%s, %s: built %v, complete %v; want complete", c.name, root, err, s != nil && s.Complete)
			}
		}
	}
}

// Nothing is fetched for IMDb's sake with no IMDb id or no IMDb episodes
// for the series: the records stay unasked and the episodes get no score.
func TestIMDbWithoutASeriesAsksNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		imdb string
		idx  *imdb.Index
	}{
		{"the mapping has no IMDb id", "", imdbTestIndex()},
		{"IMDb has no episodes for it", "tt404", imdbTestIndex()},
	} {
		for _, root := range []string{"tvdb-500", "anidb-100"} {
			mode, _, _ := strings.Cut(root, "-")
			p, net := imdbProvider(t, c.idx, withIMDbRecords(testAnchors, testSeries))
			p.lists.SetForTest(map[int]mapping.Entry{100: {AID: 100, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true},
				TMDB: mapping.Placement{ID: 77}, IMDB: c.imdb}})
			p.cfg.EpisodeCrewSources = []string{"tmdb"}
			_, _, episodes := servedScores(t, p, mode, root)
			if strings.Contains(episodes["S01E01"], "imdb") || asked(net, tvdbEpisodeRecords) > 0 {
				t.Errorf("%s, %s: S01E01 %q, records asked %d; want no IMDb score and no record", c.name, root, episodes["S01E01"], asked(net, tvdbEpisodeRecords))
			}
		}
	}
}

// With imdb listed and tvdb not first among the crew sources, TheTVDB's
// record of every episode paired with it is asked for, for its IMDb id
// (the default asks every one already); without imdb, only the gaps.
func TestIMDbAsksEveryRecord(t *testing.T) {
	want := map[string][]int{"tvdb-500": {11, 12, 13, 14}, "anidb-100": {11, 12}}
	for _, root := range []string{"tvdb-500", "anidb-100"} {
		mode, _, _ := strings.Cut(root, "-")
		for _, scored := range []bool{true, false} {
			p, net := imdbProvider(t, imdbTestIndex(), withIMDbRecords(testAnchors, testSeries))
			p.cfg.EpisodeCrewSources = []string{"tmdb", "tvdb"} // TheMovieDb gives no producers: gaps everywhere
			if !scored {
				p.cfg.ScoreSources = []string{"tmdb"}
			}
			servedScores(t, p, mode, root)
			var got []int
			for _, id := range want["tvdb-500"] {
				if net.count(fmt.Sprintf("%s%d/extended", tvdbEpisodeRecords, id)) > 0 {
					got = append(got, id)
				}
			}
			if !slices.Equal(got, want[root]) {
				t.Errorf("%s, imdb listed %v: records asked %v, want %v", root, scored, got, want[root])
			}
		}
	}
}

// laterEntries is the series with a second AniDB entry, 200, on TheTVDB's
// season 2: with the series' IMDb id (imdbOf200 "tt500") it is a season of
// the series, with its own it is a title of IMDb's.
func laterEntries(t *testing.T, imdbOf200 string) *Provider {
	t.Helper()
	answer := func(path string, q map[string][]string) (int, string) {
		if path == "api.anidb.net/httpapi" && strings.Join(q["aid"], "") == "200" {
			return 200, strings.Replace(secondXML, `id="200"`, `id="200"><titles><title type="main" xml:lang="x-jat">Kizuna Two</title></titles`, 1)
		}
		return testSeries(path, q)
	}
	p, _ := imdbProvider(t, imdbTestIndex(), withIMDbRecords(map[int]string{13: "tt503"}, answer))
	p.titles.SetForTest(map[int][]anidb.Title{100: {{Type: "main", Lang: "x-jat", Text: "Kizuna Test"}},
		200: {{Type: "main", Lang: "x-jat", Text: "Kizuna Two"}}})
	p.lists.SetForTest(map[int]mapping.Entry{
		100: {AID: 100, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true}, TMDB: mapping.Placement{ID: 77, Season: 1, Mapped: true}, IMDB: imdbSeries},
		200: {AID: 200, TVDB: mapping.Placement{ID: 500, Season: 2, Mapped: true}, TMDB: mapping.Placement{ID: 77, Season: 2, Mapped: true}, IMDB: imdbOf200},
	})
	return p
}

// A later /anidb entry whose IMDb id is the series' first entry's gets no
// show score (IMDb's describes the whole series); its episode keeps its own,
// found in the series' episodes. One with an IMDb id of its own gets that
// title's score on the show and its episodes' from that title's, matched
// with the entry's own episodes alone.
func TestIMDbLaterEntries(t *testing.T) {
	for _, c := range []struct {
		name, imdbOf200 string
		show, ep        string
	}{
		{"the series' id", imdbSeries, "", "themoviedb 9, imdb 9"},
		{"an id of its own", "tt600", "imdb 7.9", "themoviedb 9, imdb 8.8"},
		{"an id without episodes", "tt900", "imdb 8.4", "themoviedb 9, imdb 9"}, // a title; its season is the series' episodes
	} {
		p := laterEntries(t, c.imdbOf200)
		show, _, episodes := servedScores(t, p, "anidb", "anidb-200")
		if show != c.show || episodes["S01E01"] != c.ep {
			t.Errorf("%s: anidb-200's show carries %q, S01E01 %q; want %q, %q", c.name, show, episodes["S01E01"], c.show, c.ep)
		}
		if first, _, _ := servedScores(t, p, "anidb", "anidb-100"); first != "themoviedb 7.7, imdb 8.1" {
			t.Errorf("%s: the first entry's show carries %q, want TheMovieDb's and IMDb's of the series", c.name, first)
		}
	}
}

// A movie's one episode carries the movie's IMDb score, like the show.
func TestIMDbMovie(t *testing.T) {
	answer := func(path string, q map[string][]string) (int, string) {
		switch path {
		case "api.anidb.net/httpapi":
			return 200, movieXML(300, "Kizuna Film", "", 100, "2022-08-06")
		case "api.themoviedb.org/3/movie/900":
			return 200, `{"title":"TMDB Film","overview":"A film.","vote_average":7.45,"vote_count":50}`
		}
		return testSeries(path, q)
	}
	p, _ := imdbProvider(t, imdbTestIndex(), answer)
	p.titles.SetForTest(map[int][]anidb.Title{300: {{Type: "main", Lang: "x-jat", Text: "Kizuna Film"}}})
	p.lists.SetForTest(map[int]mapping.Entry{300: {AID: 300, TMDBMovie: 900, IMDB: "tt900"}})
	show, _, episodes := servedScores(t, p, "anidb", "anidb-300")
	const want = "themoviedb 7.5, imdb 8.4" // 8.44 rounds down
	if show != want || len(episodes) != 1 || episodes["S01E01"] != want {
		t.Errorf("movie: show carries %q, episodes %v; want %q on both", show, episodes, want)
	}
}

// A special-only movie's one episode is also paired with TheTVDB's special,
// which may be anchored to an IMDb id: the movie's own score wins, and the
// special's stays only when the movie has none.
func TestIMDbSpecialOnlyMovie(t *testing.T) {
	for _, c := range []struct {
		name string
		idx  *imdb.Index
		want string
	}{
		{"the movie has a score", imdbTestIndex(), "imdb 8.4"},
		{"the movie has none", imdb.NewIndex(nil, map[string][]imdb.Episode{imdbSeries: {{ID: "tt504", Season: -1, Number: -1, Score: 7.2}}}), "imdb 7.2"},
	} {
		answer := func(path string, q map[string][]string) (int, string) {
			if path == "api.anidb.net/httpapi" {
				return 200, movieXML(400, "Kizuna Movie", "", 100, "2022-08-06")
			}
			return testSeries(path, q)
		}
		p, _ := imdbProvider(t, c.idx, withIMDbRecords(map[int]string{14: "tt504"}, answer))
		p.titles.SetForTest(map[int][]anidb.Title{400: {{Type: "main", Lang: "x-jat", Text: "Kizuna Movie"}}})
		p.lists.SetForTest(map[int]mapping.Entry{
			50:  {AID: 50, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true}, IMDB: imdbSeries},
			400: {AID: 400, TVDB: mapping.Placement{ID: 500, Season: 0, Mapped: true}, IMDB: "tt900"},
		})
		_, _, episodes := servedScores(t, p, "anidb", "anidb-400")
		if got := episodes["S01E01"]; !strings.HasSuffix(got, c.want) {
			t.Errorf("%s: S01E01 carries %q, want it to end with %q", c.name, got, c.want)
		}
	}
}

// Plex's episodes are anchors when its list is read anyway: a Guid names
// the IMDb id of an episode TheTVDB's records don't. Here IMDb has four
// episodes in one season for TheTVDB's three, so in order S1E2 would be
// tt501; Plex anchors it on tt502 (and the special). Plex is asked for
// nothing for IMDb's sake: with its list read by no setting, it isn't asked,
// and the order decides alone.
func TestIMDbPlexAnchors(t *testing.T) {
	idx := imdb.NewIndex(map[string]float64{imdbSeries: 8.1}, map[string][]imdb.Episode{imdbSeries: {
		{ID: "tt500a", Season: 1, Number: 1, Score: 3},
		{ID: "tt501", Season: 1, Number: 2, Score: 7.5},
		{ID: "tt502", Season: 1, Number: 3, Score: 6.84},
		{ID: "tt503", Season: 1, Number: 4, Score: 9},
		{ID: "tt504", Season: -1, Number: -1, Score: 7.2},
	}})
	guid := func(season, n int, id string) string {
		return strings.Replace(plexEpisode(season, n, "Plex"), `{"index"`, `{"Guid":[{"id":"imdb://`+id+`"},{"id":"tvdb://1"}],"index"`, 1)
	}
	answer := func(path string, q map[string][]string) (int, string) {
		switch strings.TrimPrefix(path, plexHost) {
		case "/library/metadata/p500s0/children":
			return 200, plexList(guid(0, 1, "tt504"))
		case "/library/metadata/p500s1/children":
			return 200, plexList(plexEpisode(1, 1, "Plex One"), guid(1, 2, "tt502"))
		}
		return plexService(testSeries)(path, q)
	}
	for _, root := range []string{"tvdb-500", "anidb-100"} {
		mode, _, _ := strings.Cut(root, "-")
		p, net := imdbProvider(t, idx, answer) // no TheTVDB record names an IMDb id
		withPlex(t, p, net)
		_, _, episodes := servedScores(t, p, mode, root)
		want := map[string]string{"S01E01": "themoviedb 8, imdb 3", "S01E02": "themoviedb 6.3, imdb 6.8"}
		if mode == "tvdb" {
			want["S02E03"], want["S00E01"] = "themoviedb 9, imdb 9", "imdb 7.2"
		}
		if !maps.Equal(episodes, want) {
			t.Errorf("%s: episodes carry %v, want %v", root, episodes, want)
		}
		got := map[string]string{}
		for _, e := range reportEpisodes(t, p, root) {
			got[fmt.Sprintf("S%02dE%02d", e.Season, e.Index)] = e.IMDb
		}
		if got["S01E02"] != "6.8: anchor (Plex)" {
			t.Errorf("%s: the report says %q for S01E02, want %q", root, got["S01E02"], "6.8: anchor (Plex)")
		}
		// Plex out of every setting that reads its list: IMDb doesn't ask for it.
		p2, net2 := imdbProvider(t, idx, answer)
		withPlex(t, p2, net2)
		unlist(t, p2, "plex")
		p2.cfg.CrewPhotosFromPlex = false
		_, _, episodes = servedScores(t, p2, mode, root)
		if n := plexAsked(net2, "/children"); n > 0 || episodes["S01E02"] != "themoviedb 6.3, imdb 7.5" {
			t.Errorf("%s: Plex's episode lists asked %d times, S01E02 carries %q; want none asked and the order's tt501 (7.5)", root, n, episodes["S01E02"])
		}
	}
}

// The match report says, per episode, how its IMDb score was found or why
// there is none, and the show's Score row names imdb with its value. In both
// modes.
func TestIMDbReport(t *testing.T) {
	for _, root := range []string{"tvdb-500", "anidb-100"} {
		mode, _, _ := strings.Cut(root, "-")
		p, _ := imdbProvider(t, imdbTestIndex(), withIMDbRecords(testAnchors, testSeries))
		rec := report.NewRecorder(root, mode)
		if _, err := p.buildShow(report.WithRecorder(context.Background(), rec), root); err != nil {
			t.Fatal(err)
		}
		var field *report.Field
		for _, f := range rec.Facts().Fields {
			if f.Name == "Score" {
				field = &f
			}
		}
		if field == nil || field.Offered["imdb"] != "8.1" || !slices.Contains(field.Used, "imdb") {
			t.Errorf("%s: the Score row is %+v, want imdb used with 8.1", root, field)
		}
		got := map[string]string{}
		for _, e := range reportEpisodes(t, p, root) {
			got[fmt.Sprintf("S%02dE%02d", e.Season, e.Index)] = e.IMDb
		}
		want := map[string]string{"S01E01": "7.5: anchor (TheTVDB)", "S01E02": "6.8: in order"}
		if mode == "tvdb" {
			want["S02E03"], want["S00E01"] = "9.0: in order", "7.2: anchor (TheTVDB)"
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: the report's IMDb lines are %v, want %v", root, got, want)
		}
	}
}

// reportEpisodes is the episode rows of a show's match report, after a
// build with the reports on.
func reportEpisodes(t *testing.T, p *Provider, root string) []report.Episode {
	t.Helper()
	s, err := p.buildShow(report.WithRecorder(context.Background(), report.NewRecorder(root, "x")), root)
	if err != nil {
		t.Fatal(err)
	}
	var out []report.Episode
	for _, season := range s.Seasons() {
		for i := range s.Episodes[season] {
			ep := &s.Episodes[season][i]
			it := Item{}
			it.Rating = ep.scores.ratings()
			out = append(out, sentEpisode(it, ep, ""))
		}
	}
	return out
}

// Why an episode has no IMDb score is in the report: a special no anchor
// names, a gap of different counts between two anchors, an episode IMDb has
// without a rating.
func TestIMDbReportReasons(t *testing.T) {
	// IMDb has S1E1..S1E3 for TheTVDB's S1E1, S1E2 and S2E1, the first and the
	// last anchored: the gap between them has one slot against one episode
	// (tt502 is the one, unrated). Specials: none anchored.
	idx := imdb.NewIndex(nil, map[string][]imdb.Episode{imdbSeries: {
		{ID: "tt501", Season: 1, Number: 1, Score: 7.5},
		{ID: "tt502", Season: 1, Number: 2},
		{ID: "tt503", Season: 2, Number: 1, Score: 9},
	}})
	p, _ := imdbProvider(t, idx, withIMDbRecords(map[int]string{11: "tt501", 13: "tt503"}, testSeries))
	got := map[string]string{}
	for _, e := range reportEpisodes(t, p, "tvdb-500") {
		got[fmt.Sprintf("S%02dE%02d", e.Season, e.Index)] = e.IMDb
	}
	want := map[string]string{"S01E01": "7.5: anchor (TheTVDB)", "S01E02": "none: IMDb has no rating", "S02E03": "9.0: anchor (TheTVDB)",
		"S00E01": "none: special without an IMDb id"}
	if !maps.Equal(got, want) {
		t.Errorf("report lines %v, want %v", got, want)
	}

	// Two anchors with two TheTVDB episodes between them and one on IMDb's side.
	idx = imdb.NewIndex(nil, map[string][]imdb.Episode{imdbSeries: {
		{ID: "tt501", Season: 1, Number: 1, Score: 7.5},
		{ID: "tt503", Season: 2, Number: 1, Score: 9},
	}})
	p, _ = imdbProvider(t, idx, withIMDbRecords(map[int]string{11: "tt501", 13: "tt503"}, testSeries))
	for _, e := range reportEpisodes(t, p, "tvdb-500") {
		if e.Season == 1 && e.Index == 2 && e.IMDb != "none: gap counts differ" {
			t.Errorf("S01E02: report line %q, want %q", e.IMDb, "none: gap counts differ")
		}
	}
}

// newIMDbMatch: TheTVDB's records first, Plex's for what they don't name; an
// anchor both give is one.
func TestNewIMDbMatchAnchors(t *testing.T) {
	eps := []sources.Episode{{ID: 1, Season: 1, Number: 1}, {ID: 2, Season: 1, Number: 2}, {ID: 3, Season: 1, Number: 3}}
	series := []imdb.Episode{{ID: "ttA", Season: 1, Number: 1, Score: 5}, {ID: "ttB", Season: 1, Number: 2, Score: 6}, {ID: "ttC", Season: 1, Number: 3, Score: 7}}
	records := map[int]sources.Crew{1: {IMDb: "ttA"}}
	plex := []sources.Episode{{Season: 1, Number: 1, Crew: sources.Crew{IMDb: "ttX"}}, // TheTVDB's wins
		{Season: 1, Number: 3, Crew: sources.Crew{IMDb: "ttC"}}, {Season: 4, Number: 4, Crew: sources.Crew{IMDb: "ttB"}}}
	m := newIMDbMatch(eps, series, records, plex)
	for sp, want := range map[[2]int]imdb.How{{1, 1}: imdb.HowAnchorTVDB, {1, 2}: imdb.HowBetween, {1, 3}: imdb.HowAnchorPlex} {
		if r, ok := m.of(sp[0], sp[1]); !ok || r.How != want {
			t.Errorf("S%dE%d: %+v %v, want %v", sp[0], sp[1], r, ok, want)
		}
	}
	if _, ok := m.of(2, 1); ok {
		t.Error("an episode that isn't a slot has a result")
	}
}

// Requests wait for IMDb's first refresh, after the lists' load: a show built
// before the index is swapped in would carry no IMDb score, and be kept for
// its hour. A request is answered with the score once an index is set and the
// signal closes; with the signal closed and no index it is answered at once,
// without one (the same complete show as with no download); Stop releases a
// waiting request. The request may not have reached the wait when the index is
// set: it is answered with the score either way, and without the wait it
// would be built without it.
func TestRequestsWaitForIMDbsFirstRefresh(t *testing.T) {
	const path = "/tvdb/library/metadata/tvdb-500"
	scoreSet := func(t *testing.T) (*Provider, func()) {
		t.Helper()
		p, _ := imdbProvider(t, nil, withIMDbRecords(testAnchors, testSeries))
		t.Setenv("SCORE_SOURCES", "tmdb,imdb")
		p.cfg.ScoreSources = scoreListOf("tmdb,imdb")
		return p, p.IMDbLoading()
	}
	t.Run("an index arrives", func(t *testing.T) {
		p, done := scoreSet(t)
		answered := make(chan *httptest.ResponseRecorder, 1)
		go func() { answered <- plexRequest(context.Background(), p, "GET", path, "") }()
		p.imdb.SetForTest(imdbTestIndex())
		done()
		rec := <-answered
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "imdb://image.rating") {
			t.Errorf("answered %d %s, want the show with IMDb's score", rec.Code, rec.Body)
		}
	})
	t.Run("no index", func(t *testing.T) {
		p, done := scoreSet(t)
		done()
		done() // again: nothing
		rec := plexRequest(context.Background(), p, "GET", path, "")
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "imdb://image.rating") {
			t.Errorf("answered %d %s, want the show without IMDb's score", rec.Code, rec.Body)
		}
	})
	t.Run("stopping", func(t *testing.T) {
		p, _ := scoreSet(t)
		answered := make(chan *httptest.ResponseRecorder, 1)
		go func() { answered <- plexRequest(context.Background(), p, "GET", path, "") }()
		p.Stop()
		rec := <-answered
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"stopping"`) {
			t.Errorf("stopped while waiting: %d %s, want 503 stopping", rec.Code, rec.Body)
		}
	})
}
