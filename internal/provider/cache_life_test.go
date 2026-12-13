package provider

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kizuna/internal/fetch"
	"kizuna/internal/sources"
)

// TheTVDB's show records (series text, artwork, the series record) live by
// the phase of the build that asks for them: /anidb's by the AniDB entry's
// end date, /tvdb's by TheTVDB's episode list. Cached 10 days ago, they cost
// a finished show nothing and an airing one a download. The phase is never
// stored with a file: the series record both builds share is fresh for the
// /anidb build of a finished entry and asked again by the /tvdb build of the
// series, which still airs.
func TestTVDBRecordsTakeTheBuildsPhase(t *testing.T) {
	defaultLists(t)
	recent := time.Now().Add(-3 * day).Format("2006-01-02")
	records := []string{
		"api4.thetvdb.com/v4/series/500/extended",
		"api4.thetvdb.com/v4/series/500/artworks",
		"api4.thetvdb.com/v4/series/500/translations/eng",
	}
	for _, c := range []struct {
		name  string
		root  string
		aired string // TheTVDB's episodes' date
		end   string // the AniDB entry's end date; "": the fixture's (2009), "none": none
		asked bool
	}{
		{"/tvdb, finished", "tvdb-500", "1999-10-20", "", false},
		{"/tvdb, airing", "tvdb-500", recent, "", true},
		{"/anidb, finished", "anidb-100", "1999-10-20", "", false},
		{"/anidb, entry with no end date", "anidb-100", "1999-10-20", "none", true},
		{"/anidb, entry finished, TheTVDB's series airing", "anidb-100", recent, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, n, dir := lifeProvider(t, c.aired, c.end)
			if _, err := p.buildShow(context.Background(), c.root); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			for _, u := range records {
				if n.count(u) != 1 {
					t.Fatalf("first build: %s asked %d times, want 1 (the test needs it asked)", u, n.count(u))
				}
			}
			backdateTree(t, dir, 10*day)
			if _, err := p.buildShow(context.Background(), c.root); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			want := 1
			if c.asked {
				want = 2
			}
			for _, u := range records {
				if got := n.count(u); got != want {
					t.Errorf("%s asked %d times in two builds, want %d", u, got, want)
				}
			}
		})
	}

	t.Run("one file, two builds", func(t *testing.T) {
		p, n, dir := lifeProvider(t, recent, "")
		if _, err := p.buildShow(context.Background(), "anidb-100"); err != nil {
			t.Fatal(err)
		}
		p.tvdb.WaitIdle()
		backdateTree(t, dir, 10*day)
		const u = "api4.thetvdb.com/v4/series/500/extended"
		if _, err := p.buildShow(context.Background(), "anidb-100"); err != nil {
			t.Fatal(err)
		}
		if got := n.count(u); got != 1 {
			t.Errorf("/anidb build of a finished entry: series record asked %d times, want 1 (fresh)", got)
		}
		if _, err := p.buildShow(context.Background(), "tvdb-500"); err != nil {
			t.Fatal(err)
		}
		p.tvdb.WaitIdle()
		if got := n.count(u); got != 2 {
			t.Errorf("/tvdb build of the airing series: series record asked %d times in all, want 2", got)
		}
	})
}

const day = 24 * time.Hour

// lifeProvider is a provider whose TheTVDB series 500 has its episodes aired
// on aired and whose AniDB entry 100 ends on end (as in
// TestTVDBRecordsTakeTheBuildsPhase), with TheTVDB's cache in dir.
func lifeProvider(t *testing.T, aired, end string) (*Provider, *fakeNet, string) {
	t.Helper()
	anidbAnswer := anidbWithEnd(end)
	n := &fakeNet{answer: func(path string, q map[string][]string) (int, string) {
		switch path {
		case "api.anidb.net/httpapi":
			return 200, anidbAnswer
		case "api4.thetvdb.com/v4/series/500/episodes/official/eng":
			return 200, `{"data":{"episodes":[
				{"id":11,"seasonNumber":1,"number":1,"name":"TVDB One","aired":"` + aired + `"},
				{"id":12,"seasonNumber":1,"number":2,"name":"TVDB Two","aired":"` + aired + `"}]},"links":{"next":null}}`
		case "api4.thetvdb.com/v4/series/500/extended":
			return 200, `{"data":{"firstAired":"1999-04-01","seasons":[{"id":501,"number":1,"type":{"type":"official"}}]}}`
		case "api4.thetvdb.com/v4/series/500/artworks":
			return 200, `{"data":{"artworks":[{"type":2,"image":"/p.jpg"}]}}`
		case "api4.thetvdb.com/v4/series/500/translations/eng":
			return 200, `{"data":{"name":"TVDB Name","overview":"From TheTVDB."}}`
		}
		return testSeries(path, q)
	}}
	p := newTestProvider(t, n)
	dir := t.TempDir()
	f := fetch.New(dir)
	f.SetTransport(n)
	p.tvdb = sources.NewTVDB(f, "key", "", "")
	f.ThrottleAll(0) // after NewTVDB: it sets its host's gap
	return p, n, dir
}

// anidbWithEnd is anidbXML ending on end: "" keeps its 2009 end date,
// "none" drops it.
func anidbWithEnd(end string) string {
	switch end {
	case "":
		return anidbXML
	case "none":
		return strings.Replace(anidbXML, "<enddate>2009-06-01</enddate>", "", 1)
	}
	return strings.Replace(anidbXML, "2009-06-01", end, 1)
}

// backdateTree makes every file under dir age old, an hour more.
func backdateTree(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	old := time.Now().Add(-age - time.Hour)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			err = os.Chtimes(path, old, old)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Plex's answers about a show (its record, pictures, season list and
// episode pages) live by the phase of the build that asks, in both modes.
// /anidb's episode list starts before AniDB's answer, with the cached AniDB
// entry's phase; /tvdb's starts once TheTVDB's list is in, with its phase.
// Cached 10 days ago, they cost a finished show nothing and an airing one a
// download; 41 days old, both are asked again.
func TestPlexAnswersTakeTheBuildsPhase(t *testing.T) {
	defaultLists(t)
	recent := time.Now().Add(-3 * day).Format("2006-01-02")
	pages := []string{"/library/metadata/p500", "/library/metadata/p500/images", "/library/metadata/p500/children",
		"/library/metadata/p500s0/children", "/library/metadata/p500s1/children", "/library/metadata/p500s2/children"}
	for _, c := range []struct {
		name  string
		root  string
		aired string // TheTVDB's episodes' date
		end   string // the AniDB entry's end date; "": the fixture's (2009), "none": none
		age   time.Duration
		asked bool
	}{
		{"/tvdb, finished, 10 days", "tvdb-500", "1999-10-20", "", 10 * day, false},
		{"/tvdb, airing, 10 days", "tvdb-500", recent, "", 10 * day, true},
		{"/tvdb, finished, 41 days", "tvdb-500", "1999-10-20", "", 41 * day, true},
		{"/anidb, finished, 10 days", "anidb-100", "1999-10-20", "", 10 * day, false},
		{"/anidb, airing, 10 days", "anidb-100", "1999-10-20", "none", 10 * day, true},
		{"/anidb, finished, 41 days", "anidb-100", "1999-10-20", "", 41 * day, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, n, dir := lifeProvider(t, c.aired, c.end)
			n.answer = plexService(n.answer)
			plexDir := t.TempDir()
			f := fetch.New(plexDir)
			f.SetTransport(n)
			p.plex = sources.NewPlex(f, "token")
			f.ThrottleAll(0)
			p.cfg.ArtAllSources = true
			if _, err := p.buildShow(context.Background(), c.root); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			for _, u := range pages {
				if n.count(plexHost+u) != 1 {
					t.Fatalf("first build: %s asked %d times, want 1 (the test needs it asked)", u, n.count(plexHost+u))
				}
			}
			backdateTree(t, dir, c.age)
			backdateTree(t, plexDir, c.age)
			if _, err := p.buildShow(context.Background(), c.root); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			want := 1
			if c.asked {
				want = 2
			}
			for _, u := range pages {
				if got := n.count(plexHost + u); got != want {
					t.Errorf("%s asked %d times in two builds, want %d", u, got, want)
				}
			}
		})
	}
}

// TheMovieDb's records live by the phase of the build that asks for them, in
// both modes, and in both the lists that start before the build's phase is
// known: /anidb's start from the cached AniDB entry's phase, /tvdb's from the
// cached TheTVDB list's (CachedPhase). Cached 10 days ago, they cost a
// finished show nothing and an airing one a download.
func TestTMDBRecordsTakeTheBuildsPhase(t *testing.T) {
	defaultLists(t)
	recent := time.Now().Add(-3 * day).Format("2006-01-02")
	records := []string{
		"api.themoviedb.org/3/tv/77",          // the season list (and details, text)
		"api.themoviedb.org/3/tv/77/season/1", // the episode list
		"api.themoviedb.org/3/tv/77/images",
	}
	for _, c := range []struct {
		name  string
		root  string
		aired string // TheTVDB's episodes' date
		end   string // the AniDB entry's end date; "": the fixture's (2009), "none": none
		asked bool
	}{
		{"/tvdb, finished", "tvdb-500", "1999-10-20", "", false},
		{"/tvdb, airing", "tvdb-500", recent, "", true},
		{"/anidb, finished", "anidb-100", "1999-10-20", "", false},
		{"/anidb, entry with no end date", "anidb-100", "1999-10-20", "none", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, n, dir := lifeProvider(t, c.aired, c.end)
			f := fetch.New(dir)
			f.SetTransport(n)
			p.tmdb = sources.NewTMDB(f, "key")
			f.ThrottleAll(0)
			if _, err := p.buildShow(context.Background(), c.root); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			before := make([]int, len(records))
			for i, u := range records {
				if before[i] = n.count(u); before[i] == 0 {
					t.Fatalf("first build: %s not asked (the test needs it asked)", u)
				}
			}
			backdateTree(t, dir, 10*day)
			if _, err := p.buildShow(context.Background(), c.root); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			for i, u := range records {
				got := n.count(u)
				// asked: each record behind u (tv-77.json and its details
				// share a path) asked again, so twice what the first build asked.
				if c.asked && got != 2*before[i] || !c.asked && got != before[i] {
					t.Errorf("%s asked %d times, then %d after 10 days; asked again: want %v", u, before[i], got, c.asked)
				}
			}
		})
	}
}

// /anidb's episode lists: one that starts ahead of AniDB's answer takes the
// cached entry's phase; one that doesn't (Plex's, when it isn't read anyway,
// or every list when none starts ahead) takes the build's, once it is known.
func TestEpisodeListsPhases(t *testing.T) {
	for _, c := range []struct {
		name                 string
		ahead, plexEarly     bool
		tmdbPhase, plexPhase sources.Phase
	}{
		{"none ahead", false, false, sources.Finished, sources.Finished},
		{"ahead, Plex's list not read early", true, false, sources.Airing, sources.Finished},
		{"ahead, Plex's list too", true, true, sources.Airing, sources.Airing},
	} {
		l := episodeLists{plexEarly: c.plexEarly}
		var g group
		if c.ahead {
			l.start(&g, sources.Airing) // no cached entry
		}
		g.Wait()
		l.settle(sources.Finished) // AniDB's answer: finished
		if l.tmdbPhase != c.tmdbPhase || l.plexPhase != c.plexPhase {
			t.Errorf("%s: TheMovieDb's list %v, Plex's %v; want %v, %v", c.name, l.tmdbPhase, l.plexPhase, c.tmdbPhase, c.plexPhase)
		}
	}
}
