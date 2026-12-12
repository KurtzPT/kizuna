package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"kizuna/internal/anidb"
	"kizuna/internal/mapping"
	"kizuna/internal/report"
)

// The audience scores (SCORE_SOURCES), through the answers Plex gets: the
// fakes are testSeries' TheMovieDb (series 7.66, episodes 8.04, 6.25 and 9)
// and plexService's Plex (series 6.94, episodes 8.1, 8.2, 8.1 and 8.1).

// scoreNet is a provider with every source answering from answer, Plex set
// up (plexService(testSeries) answers for it and the others).
func scoreNet(t *testing.T, answer func(string, map[string][]string) (int, string)) (*Provider, *fakeNet) {
	t.Helper()
	defaultLists(t)
	net := &fakeNet{answer: answer}
	p := newTestProvider(t, net)
	withPlex(t, p, net)
	return p, net
}

// ratingText is an item's Rating list as "image value", one per entry, in
// the order sent; "" for none.
func ratingText(rs []Rating) string {
	var out []string
	for _, r := range rs {
		if r.Type != "audience" {
			out = append(out, "?"+r.Type)
		}
		out = append(out, strings.TrimSuffix(r.Image, "://image.rating")+" "+strconv.FormatFloat(r.Value, 'f', -1, 64))
	}
	return strings.Join(out, ", ")
}

// servedScores is what Plex gets from p's answers: the show's scores, each
// season's, and each episode's, "S01E02": the ratingText of the item.
func servedScores(t *testing.T, p *Provider, mode, root string) (show string, seasons, episodes map[string]string) {
	t.Helper()
	base := "/" + mode + "/library/metadata/" + root
	c, _ := getContainer(t, p, base, nil)
	show = ratingText(c.MediaContainer.Metadata[0].Rating)
	seasons, episodes = map[string]string{}, map[string]string{}
	c, _ = getContainer(t, p, base+"/children", nil)
	for _, it := range c.MediaContainer.Metadata {
		seasons[fmt.Sprintf("S%02d", *it.Index)] = ratingText(it.Rating)
	}
	c, _ = getContainer(t, p, base+"/grandchildren", nil)
	for _, it := range c.MediaContainer.Metadata {
		episodes[fmt.Sprintf("S%02dE%02d", *it.ParentIndex, *it.Index)] = ratingText(it.Rating)
	}
	return show, seasons, episodes
}

// A show and an episode carry TheMovieDb's entry and IMDb's, in that order,
// out of 10 with one decimal (6.25 rounds away from zero: 6.3); a season
// carries none. A special has no TheMovieDb episode. In both modes.
func TestScoresServed(t *testing.T) {
	for _, mode := range []string{"anidb", "tvdb"} {
		p, _ := scoreNet(t, plexService(testSeries))
		root := map[string]string{"anidb": "anidb-100", "tvdb": "tvdb-500"}[mode]
		show, seasons, episodes := servedScores(t, p, mode, root)
		if want := "themoviedb 7.7, imdb 6.9"; show != want {
			t.Errorf("%s: show carries %q, want %q", mode, show, want)
		}
		want := map[string]string{"S01E01": "themoviedb 8, imdb 8.1", "S01E02": "themoviedb 6.3, imdb 8.2"}
		if mode == "tvdb" {
			want["S02E03"], want["S00E01"] = "themoviedb 9, imdb 8.1", "imdb 8.1"
		}
		if !maps.Equal(episodes, want) {
			t.Errorf("%s: episodes carry %v, want %v", mode, episodes, want)
		}
		for n, got := range seasons {
			if got != "" {
				t.Errorf("%s: season %s carries %q, want none", mode, n, got)
			}
		}
	}
}

// The entries are in the JSON as the provider spec has them (image, type
// audience, value), with the one decimal Kizuna rounds to.
func TestScoresJSON(t *testing.T) {
	p, _ := scoreNet(t, plexService(testSeries))
	rec := plexRequest(context.Background(), p, "GET", "/tvdb/library/metadata/tvdb-500", "")
	want := `"Rating":[{"image":"themoviedb://image.rating","type":"audience","value":7.7},` +
		`{"image":"imdb://image.rating","type":"audience","value":6.9}]`
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("show JSON %s, want it to hold %s", rec.Body, want)
	}
}

// audienceRating is IMDb's score, else TheMovieDb's, with its image, on the
// show and on an episode: from the served JSON. With no score the keys are
// not sent.
func TestScoresAudienceRating(t *testing.T) {
	for _, c := range []struct {
		name, list string
		answer     func(string, map[string][]string) (int, string)
		show, ep   string // "value image"; "" = neither key
	}{
		{"both scores", "tmdb,imdb", plexService(testSeries), "6.9 imdb://image.rating", "8.1 imdb://image.rating"},
		{"only TheMovieDb's", "tmdb,imdb", plexWithoutIMDb, "7.7 themoviedb://image.rating", "8 themoviedb://image.rating"},
		{"only TheMovieDb's listed", "tmdb", plexService(testSeries), "7.7 themoviedb://image.rating", "8 themoviedb://image.rating"},
		{"none", "none", plexService(testSeries), "", ""},
	} {
		for _, root := range []string{"tvdb-500", "anidb-100"} {
			defaultLists(t)
			t.Setenv("SCORE_SOURCES", c.list)
			net := &fakeNet{answer: c.answer}
			p := newTestProvider(t, net)
			withPlex(t, p, net)
			mode, _, _ := strings.Cut(root, "-")
			base := "/" + mode + "/library/metadata/" + root
			for path, want := range map[string]string{base: c.show, base + "/grandchildren": c.ep} {
				cont, rec := getContainer(t, p, path, nil)
				it := cont.MediaContainer.Metadata[0]
				for _, e := range cont.MediaContainer.Metadata { // the episodes: S01E01
					if e.ParentIndex != nil && *e.ParentIndex == 1 && *e.Index == 1 {
						it = e
					}
				}
				var got string
				if it.AudienceRating != 0 {
					got = strconv.FormatFloat(it.AudienceRating, 'f', -1, 64) + " " + it.AudienceRatingImage
				}
				if got != want {
					t.Errorf("%s, %s: audienceRating %q, want %q", c.name, path, got, want)
				}
				if has := strings.Contains(rec.Body.String(), `"audienceRating`); has != (want != "") {
					t.Errorf("%s, %s: audienceRating keys sent %v, want %v", c.name, path, has, want != "")
				}
			}
		}
	}
}

// SCORE_SOURCES=imdb without a Plex token sends no score at all: IMDb's is
// Plex's, and TheMovieDb's isn't listed. A source that is listed but not
// set up (TheMovieDb without its key) gives nothing either.
func TestScoresNeedTheirSource(t *testing.T) {
	for _, c := range []struct {
		name, list string
		plex       bool
		want       string
	}{
		{"imdb, no Plex token", "imdb", false, ""},
		{"imdb, Plex token", "imdb", true, "imdb 6.9"},
		{"tmdb, no Plex token", "tmdb", false, "themoviedb 7.7"},
		{"both, no Plex token", "tmdb,imdb", false, "themoviedb 7.7"},
		{"none", "none", true, ""},
	} {
		defaultLists(t)
		t.Setenv("SCORE_SOURCES", c.list)
		net := &fakeNet{answer: plexService(testSeries)}
		p := newTestProvider(t, net)
		if c.plex {
			withPlex(t, p, net)
		}
		for _, root := range []string{"tvdb-500", "anidb-100"} {
			mode, _, _ := strings.Cut(root, "-")
			show, _, episodes := servedScores(t, p, mode, root)
			if show != c.want {
				t.Errorf("%s, %s: show carries %q, want %q", c.name, root, show, c.want)
			}
			if got := episodes["S01E01"]; strings.Contains(got, "imdb") != strings.Contains(c.want, "imdb") ||
				strings.Contains(got, "themoviedb") != strings.Contains(c.want, "themoviedb") {
				t.Errorf("%s, %s: S01E01 carries %q, the show %q", c.name, root, got, c.want)
			}
		}
	}
}

// plexWithoutIMDb answers like plexService, but Plex's show has only a
// TheMovieDb and a Rotten Tomatoes entry, and its season no score at all.
func plexWithoutIMDb(path string, q map[string][]string) (int, string) {
	switch strings.TrimPrefix(path, plexHost) {
	case "/library/metadata/p500":
		return 200, plexList(`{"title":"Plex Name","contentRating":"TV-14","Rating":[{"image":"themoviedb://image.rating","type":"audience","value":7.1},
			{"image":"rottentomatoes://image.rating.ripe","type":"critic","value":9.1}]}`)
	case "/library/metadata/p500s1/children":
		return 200, plexList(`{"index":1,"title":"Plex One"}`, `{"index":2,"title":"Plex Two"}`) // no score at all
	}
	return plexService(testSeries)(path, q)
}

// A source with no score leaves the other's entry alone: TheMovieDb's series
// without votes (whatever its average says), Plex's item with only
// TheMovieDb's and Rotten Tomatoes' entries (no IMDb one).
func TestScoresOneSourceHasNone(t *testing.T) {
	noVotes := func(path string, q map[string][]string) (int, string) {
		if path == "api.themoviedb.org/3/tv/77" && len(q["append_to_response"]) == 0 {
			return 200, `{"name":"TMDB Name","vote_average":8.8,"vote_count":0,"seasons":[{"season_number":1},{"season_number":2}]}`
		}
		return testSeries(path, q)
	}
	for _, c := range []struct {
		name         string
		answer       func(string, map[string][]string) (int, string)
		show, ep1, e string // the show's entries, S01E01's, S02E03's (/tvdb: the absolute number)
	}{
		{"TheMovieDb's votes 0", plexService(noVotes), "imdb 6.9", "themoviedb 8, imdb 8.1", "themoviedb 9, imdb 8.1"},
		{"no IMDb entry on Plex's items", plexWithoutIMDb, "themoviedb 7.7", "themoviedb 8", "themoviedb 9, imdb 8.1"},
	} {
		defaultLists(t)
		net := &fakeNet{answer: c.answer}
		p := newTestProvider(t, net)
		withPlex(t, p, net)
		for _, root := range []string{"tvdb-500", "anidb-100"} {
			mode, _, _ := strings.Cut(root, "-")
			show, _, episodes := servedScores(t, p, mode, root)
			if show != c.show || episodes["S01E01"] != c.ep1 {
				t.Errorf("%s, %s: show carries %q, S01E01 %q; want %q, %q", c.name, root, show, episodes["S01E01"], c.show, c.ep1)
			}
			if root == "tvdb-500" && episodes["S02E03"] != c.e {
				t.Errorf("%s, %s: S02E03 carries %q, want %q", c.name, root, episodes["S02E03"], c.e)
			}
		}
	}
}

// A later AniDB entry of a series gets no show score from a site that has
// the series' first entry: TheMovieDb's and Plex's describe the whole
// series, as their titles do. Its episodes keep their own scores.
func TestScoresLaterEntry(t *testing.T) {
	answer := func(path string, q map[string][]string) (int, string) {
		if path == "api.anidb.net/httpapi" && strings.Join(q["aid"], "") == "200" {
			return 200, `<anime id="200"><type>TV Series</type><titles><title type="main" xml:lang="x-jat">Kizuna Two</title></titles>
<episodes><episode><epno type="1">1</epno><title xml:lang="en">Second Start</title></episode></episodes></anime>`
		}
		return testSeries(path, q)
	}
	p, _ := scoreNet(t, plexService(answer))
	p.titles.SetForTest(map[int][]anidb.Title{100: {{Type: "main", Lang: "x-jat", Text: "Kizuna Test"}},
		200: {{Type: "main", Lang: "x-jat", Text: "Kizuna Two"}}})
	p.lists.SetForTest(map[int]mapping.Entry{
		100: {AID: 100, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true}, TMDB: mapping.Placement{ID: 77, Season: 1, Mapped: true}},
		200: {AID: 200, TVDB: mapping.Placement{ID: 500, Season: 2, Mapped: true}, TMDB: mapping.Placement{ID: 77, Season: 2, Mapped: true}},
	})
	if !p.lists.StartsShow("tvdb", 100) || p.lists.StartsShow("tvdb", 200) || !p.lists.StartsShow("tmdb", 100) || p.lists.StartsShow("tmdb", 200) {
		t.Fatal("premise: entry 100 starts the series on both sites, entry 200 doesn't")
	}
	for root, want := range map[string]struct{ show, ep string }{
		"anidb-100": {"themoviedb 7.7, imdb 6.9", "themoviedb 8, imdb 8.1"},
		"anidb-200": {"", "themoviedb 9, imdb 8.1"},
	} {
		show, _, episodes := servedScores(t, p, "anidb", root)
		if show != want.show || episodes["S01E01"] != want.ep {
			t.Errorf("%s: show carries %q, S01E01 %q; want %q, %q", root, show, episodes["S01E01"], want.show, want.ep)
		}
	}
}

// A movie's one episode is the movie: it carries the show's scores.
func TestScoresMovie(t *testing.T) {
	answer := func(path string, q map[string][]string) (int, string) {
		switch path {
		case "api.anidb.net/httpapi":
			return 200, movieXML(300, "Kizuna Film", "", 100, "2022-08-06")
		case "api.themoviedb.org/3/movie/900":
			return 200, `{"title":"TMDB Film","overview":"A film.","vote_average":7.45,"vote_count":50}`
		}
		return testSeries(path, q)
	}
	p, _ := scoreNet(t, plexService(answer))
	p.titles.SetForTest(map[int][]anidb.Title{300: {{Type: "main", Lang: "x-jat", Text: "Kizuna Film"}}})
	p.lists.SetForTest(map[int]mapping.Entry{300: {AID: 300, TMDBMovie: 900, IMDB: "tt900"}})
	show, _, episodes := servedScores(t, p, "anidb", "anidb-300")
	const want = "themoviedb 7.5, imdb 7.2" // 7.45 rounds up
	if show != want || len(episodes) != 1 || episodes["S01E01"] != want {
		t.Errorf("movie: show carries %q, episodes %v; want %q on both", show, episodes, want)
	}
}

// The episode lists are fetched for the scores alone: with tmdb gone from
// EPISODE_TITLES and EPISODE_CREW_SOURCES (and, in /tvdb, POSTER_SOURCES),
// and likewise plex from its lists, the episodes still get both scores. With
// the source out of SCORE_SOURCES as well, its list isn't fetched.
func TestScoresFetchTheEpisodeLists(t *testing.T) {
	for _, root := range []string{"tvdb-500", "anidb-100"} {
		mode, _, _ := strings.Cut(root, "-")
		for _, list := range []string{"tmdb,imdb", "imdb", "tmdb", "none"} {
			p, net := scoreNet(t, plexService(testSeries))
			unlist(t, p, "tmdb")
			unlist(t, p, "plex")
			p.cfg.CrewPhotosFromPlex = false
			p.cfg.ScoreSources = scoreListOf(list)
			_, _, episodes := servedScores(t, p, mode, root)
			want := map[string]string{"tmdb,imdb": "themoviedb 8, imdb 8.1", "imdb": "imdb 8.1", "tmdb": "themoviedb 8", "none": ""}[list]
			if episodes["S01E01"] != want {
				t.Errorf("%s, SCORE_SOURCES=%s: S01E01 carries %q, want %q", root, list, episodes["S01E01"], want)
			}
			if got, want := net.count(tmdbSeason1) > 0, slices.Contains(p.cfg.ScoreSources, "tmdb"); got != want {
				t.Errorf("%s, SCORE_SOURCES=%s: TheMovieDb's season fetched %v, want %v", root, list, got, want)
			}
			if got, want := plexAsked(net, "s1/children") > 0, slices.Contains(p.cfg.ScoreSources, "imdb"); got != want {
				t.Errorf("%s, SCORE_SOURCES=%s: Plex's episode list fetched %v, want %v", root, list, got, want)
			}
		}
	}
}

// completeTVDB answers like testSeries, but TheTVDB's episodes have every
// value the fill takes (summary, date, runtime, picture): no gap is left for
// Plex's list to add.
func completeTVDB(path string, q map[string][]string) (int, string) {
	if path == "api4.thetvdb.com/v4/series/500/episodes/official/eng" {
		return 200, `{"data":{"episodes":[
			{"id":11,"seasonNumber":1,"number":1,"name":"TVDB One","overview":"S","aired":"2020-01-01","runtime":24,"image":"/e1.jpg"},
			{"id":12,"seasonNumber":1,"number":2,"name":"TVDB Two","overview":"S","aired":"2020-01-02","runtime":24,"image":"/e2.jpg"},
			{"id":13,"seasonNumber":2,"number":1,"name":"TVDB Three","overview":"S","aired":"2020-01-03","runtime":24,"image":"/e3.jpg"},
			{"id":14,"seasonNumber":0,"number":1,"name":"TVDB Special","overview":"S","aired":"2020-01-04","runtime":24,"image":"/e4.jpg"}]},"links":{"next":null}}`
	}
	return testSeries(path, q)
}

// servedWithoutScores is everything Plex gets for a show (the show, its
// seasons and its episodes), with the score fields cleared.
func servedWithoutScores(t *testing.T, p *Provider, mode, root string) []string {
	t.Helper()
	var out []string
	base := "/" + mode + "/library/metadata/" + root
	for _, path := range []string{base, base + "/children", base + "/grandchildren"} {
		c, _ := getContainer(t, p, path, nil)
		for i := range c.MediaContainer.Metadata {
			it := &c.MediaContainer.Metadata[i]
			it.Rating, it.AudienceRating, it.AudienceRatingImage = nil, 0, ""
		}
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	return out
}

// An episode list that is read for the scores alone gives nothing else: with
// SCORE_SOURCES=tmdb,imdb every episode has the titles (sent and offered),
// summary, picture, date, runtime and crew, and the show the same items, that
// it has with the scores off. Across lists that put Plex first, leave it out,
// leave TheMovieDb out, or leave Plex nothing to add.
func TestScoresReadLeavesTheEpisodesAlone(t *testing.T) {
	for _, c := range []struct {
		name               string
		titles, fill, crew string
		tvdb               func(string, map[string][]string) (int, string)
	}{
		{"defaults", "", "", "", testSeries},
		{"plex first", "plex,tvdb,tmdb,anidb", "plex,tvdb", "plex,tvdb,tmdb", testSeries},
		{"plex absent", "anidb,tvdb,tmdb", "tvdb", "tvdb,tmdb", testSeries},
		{"tmdb absent", "tvdb,plex", "tvdb,plex", "tvdb", testSeries},
		{"plex in titles only", "tvdb,plex", "tvdb", "none", testSeries},
		{"plex in fill only", "tvdb", "tvdb,plex", "none", testSeries},
		{"plex has nothing to add", "tvdb,plex", "tvdb,plex", "none", completeTVDB},
	} {
		for _, root := range []string{"anidb-100", "tvdb-500"} {
			mode, _, _ := strings.Cut(root, "-")
			var served [2][]string
			var eps [2]map[int][]Ep
			for i, list := range []string{"none", "tmdb,imdb"} {
				defaultLists(t)
				t.Setenv("EPISODE_TITLES", c.titles)
				t.Setenv("EPISODE_FILL_SOURCES", c.fill)
				t.Setenv("EPISODE_CREW_SOURCES", c.crew)
				t.Setenv("SCORE_SOURCES", list)
				net := &fakeNet{answer: plexService(c.tvdb)}
				p := newTestProvider(t, net) // scoreNet would reset the lists
				withPlex(t, p, net)
				served[i] = servedWithoutScores(t, p, mode, root)
				s, err := p.buildShow(report.WithRecorder(context.Background(), report.NewRecorder(root, mode)), root)
				if err != nil {
					t.Fatalf("%s, %s: %v", c.name, root, err)
				}
				eps[i] = s.Episodes
				for _, es := range eps[i] {
					for j := range es {
						es[j].scores = scores{} // what is compared is all but the scores
					}
				}
			}
			if !slices.Equal(served[0], served[1]) {
				t.Errorf("%s, %s: what Plex gets differs with the scores on:\n%s\nwant (scores off)\n%s", c.name, root, strings.Join(served[1], "\n"), strings.Join(served[0], "\n"))
			}
			if !reflect.DeepEqual(eps[0], eps[1]) {
				t.Errorf("%s, %s: the episodes differ with the scores on:\n%+v\nwant (scores off)\n%+v", c.name, root, eps[1], eps[0])
			}
		}
	}
}

// TheMovieDb's list read for the scores gives a title only when
// EPISODE_TITLES lists tmdb, in both modes.
func TestScoresTMDBTitleNeedsTheList(t *testing.T) {
	for _, root := range []string{"anidb-100", "tvdb-500"} {
		for _, titles := range []string{"tvdb,plex", "tvdb,tmdb"} {
			defaultLists(t)
			t.Setenv("EPISODE_TITLES", titles)
			net := &fakeNet{answer: plexService(testSeries)}
			p := newTestProvider(t, net)
			withPlex(t, p, net)
			s, err := p.buildShow(report.WithRecorder(context.Background(), report.NewRecorder(root, "x")), root)
			if err != nil {
				t.Fatal(err)
			}
			ep := s.Episodes[1][0]
			_, titled := ep.titles["tmdb"]
			_, paired := ep.pairs["tmdb"]
			if want := strings.Contains(titles, "tmdb"); titled != want || paired != want || ep.scores[scoreTMDB] != 8 {
				t.Errorf("%s, EPISODE_TITLES=%s: S01E01 has a TheMovieDb title %v and pair %v, want both %v; its TheMovieDb score is %v, want 8",
					root, titles, titled, paired, want, ep.scores[scoreTMDB])
			}
		}
	}
}

func scoreListOf(list string) []string {
	if list == "none" {
		return nil
	}
	return strings.Split(list, ",")
}

// The match report's Score row names each source that gave a score with its
// value, and the debug line has a score key with the same sources.
func TestScoresReportAndDebugLine(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	for _, c := range []struct {
		list      string
		used      []string
		offered   map[string]string
		debugWant string
	}{
		{"tmdb,imdb", []string{"tmdb", "imdb"}, map[string]string{"tmdb": "7.7", "imdb": "6.9"}, "score=tmdb,imdb"},
		{"imdb", []string{"imdb"}, map[string]string{"imdb": "6.9"}, "score=imdb"},
	} {
		p, _ := scoreNet(t, plexService(testSeries))
		p.cfg.ScoreSources = scoreListOf(c.list)
		rec := report.NewRecorder("anidb-100", "anidb")
		logs.Reset()
		if _, err := p.buildShow(report.WithRecorder(context.Background(), rec), "anidb-100"); err != nil {
			t.Fatal(err)
		}
		var field *report.Field
		for _, f := range rec.Facts().Fields {
			if f.Name == "Score" {
				field = &f
			}
		}
		if field == nil {
			t.Fatalf("%s: no Score row in the report's fields", c.list)
		}
		if !field.Set {
			t.Errorf("%s: the Score row is not marked as a set", c.list)
		}
		if !slices.Equal(field.Used, c.used) || !slices.Equal(field.Asked, scoreListOf(c.list)) {
			t.Errorf("%s: Score row asked %v used %v, want %v used %v", c.list, field.Asked, field.Used, scoreListOf(c.list), c.used)
		}
		for src, want := range c.offered {
			if field.Offered[src] != want {
				t.Errorf("%s: %s offered %q, want %q", c.list, src, field.Offered[src], want)
			}
		}
		if !strings.Contains(logs.String(), "show fields: source used") || !strings.Contains(logs.String(), c.debugWant+" ") {
			t.Errorf("%s: the debug line has no %q: %s", c.list, c.debugWant, logs.String())
		}
	}
}

// What a score reads that fails makes the show incomplete (rebuilt soon),
// like any value a field needs: Plex's show for IMDb's, TheMovieDb's series
// for its own. With no score listed, the same failure leaves it complete
// (every field list is left empty, so nothing else reads the source).
func TestScoresFailedReadIsIncomplete(t *testing.T) {
	for _, c := range []struct {
		name, list, fail string
	}{
		{"Plex's show", "imdb", plexItemPath},
		{"TheMovieDb's series", "tmdb", "api.themoviedb.org/3/tv/77"},
	} {
		for _, root := range []string{"tvdb-500", "anidb-100"} {
			for _, listed := range []bool{true, false} {
				p, _ := scoreNet(t, func(path string, q map[string][]string) (int, string) {
					if path == c.fail {
						return 500, `{}`
					}
					return plexService(testSeries)(path, q)
				})
				p.cfg.ScoreSources = nil
				if listed {
					p.cfg.ScoreSources = []string{c.list}
				}
				cfg := &p.cfg
				for _, l := range append(showFieldLists(cfg), &cfg.PosterSources, &cfg.BackgroundSources, &cfg.LogoSources,
					&cfg.EpisodeFillSources, &cfg.EpisodeCrewSources, &cfg.EpisodeTitles) {
					*l = nil
				}
				s, err := p.buildShow(context.Background(), root)
				if err != nil {
					t.Fatalf("%s, %s: %v", c.name, root, err)
				}
				if s.Complete == listed {
					t.Errorf("%s, %s, score listed %v: complete %v, want %v", c.name, root, listed, s.Complete, !listed)
				}
			}
		}
	}
}
