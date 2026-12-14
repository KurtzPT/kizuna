package provider

import (
	"context"
	"testing"
	"time"

	"kizuna/internal/fetch"
	"kizuna/internal/mapping"
	"kizuna/internal/sources"
)

// MyAnimeList's and Anime News Network's entries live by the phase of the
// build that asks for them, as TheTVDB's records do: /anidb's by the AniDB
// entry's end date, /tvdb's by TheTVDB's episode list. Cached 10 days ago, an
// entry costs a finished show nothing; an airing show asks ANN again (its
// week is over) and keeps MyAnimeList's (30 days). 31 days old, a finished
// show keeps both and an airing one asks both. 41 days old, both are asked
// in every case.
func TestMALANNEntriesTakeTheBuildsPhase(t *testing.T) {
	defaultLists(t)
	t.Setenv("SUMMARY_SOURCES", "mal,ann") // both are read, so both are asked
	const mal, ann = "api.myanimelist.net/v2/anime/5", "cdn.animenewsnetwork.com/encyclopedia/api.xml"
	recent := time.Now().Add(-3 * day).Format("2006-01-02")
	for _, key := range []string{"mal/v3-5.json", "ann/7.xml"} {
		if life := sources.Finished.Life(0, key); life < 32*day {
			t.Fatalf("%s: finished life %v, the test needs one over 32 days", key, life)
		}
	}
	for _, c := range []struct {
		name   string
		root   string
		aired  string // TheTVDB's episodes' date
		end    string // the AniDB entry's end date; "": the fixture's (2009)
		age    time.Duration
		askMAL bool
		askANN bool
	}{
		{name: "/tvdb, finished, 10 days", root: "tvdb-500", aired: "1999-10-20", age: 10 * day},
		{name: "/tvdb, airing, 10 days", root: "tvdb-500", aired: recent, age: 10 * day, askANN: true},
		{name: "/tvdb, finished, 31 days", root: "tvdb-500", aired: "1999-10-20", age: 31 * day},
		{name: "/tvdb, airing, 31 days", root: "tvdb-500", aired: recent, age: 31 * day, askMAL: true, askANN: true},
		{name: "/tvdb, finished, 41 days", root: "tvdb-500", aired: "1999-10-20", age: 41 * day, askMAL: true, askANN: true},
		{name: "/tvdb, airing, 41 days", root: "tvdb-500", aired: recent, age: 41 * day, askMAL: true, askANN: true},
		{name: "/anidb, finished, 10 days", root: "anidb-100", aired: "1999-10-20", age: 10 * day},
		{name: "/anidb, airing, 10 days", root: "anidb-100", aired: "1999-10-20", end: recent, age: 10 * day, askANN: true},
		{name: "/anidb, finished, 31 days", root: "anidb-100", aired: "1999-10-20", age: 31 * day},
		{name: "/anidb, airing, 31 days", root: "anidb-100", aired: "1999-10-20", end: recent, age: 31 * day, askMAL: true, askANN: true},
		{name: "/anidb, finished, 41 days", root: "anidb-100", aired: "1999-10-20", age: 41 * day, askMAL: true, askANN: true},
		{name: "/anidb, airing, 41 days", root: "anidb-100", aired: "1999-10-20", end: recent, age: 41 * day, askMAL: true, askANN: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, _, dir := lifeProvider(t, c.aired, c.end)
			net := &fakeNet{hits: map[string]int{}, answer: func(path string, q map[string][]string) (int, string) {
				switch path {
				case mal:
					return 200, `{"id":5,"synopsis":"From MAL.","genres":[],"studios":[]}`
				case ann:
					return 200, `<ann><anime id="7" name="X"><info type="Plot Summary">From ANN.</info></anime></ann>`
				}
				return 0, ""
			}}
			f := fetch.New(dir)
			f.SetTransport(net)
			p.mal = sources.NewMAL(f, "client")
			p.ann = sources.NewANN(f)
			f.ThrottleAll(0)
			p.lists.SetForTest(map[int]mapping.Entry{100: {AID: 100, TVDB: mapping.Placement{ID: 500, Season: 1, Mapped: true},
				TMDB: mapping.Placement{ID: 77}, MAL: 5, ANN: 7}})
			build := func() {
				t.Helper()
				if _, err := p.buildShow(context.Background(), c.root); err != nil {
					t.Fatal(err)
				}
				p.tvdb.WaitIdle()
			}
			build()
			if net.count(mal) != 1 || net.count(ann) != 1 {
				t.Fatalf("first build: MAL asked %d times, ANN %d, want 1 each (the test needs both asked)", net.count(mal), net.count(ann))
			}
			backdateTree(t, dir, c.age)
			build()
			for _, s := range []struct {
				name string
				path string
				ask  bool
			}{{"MAL", mal, c.askMAL}, {"ANN", ann, c.askANN}} {
				want := 1
				if s.ask {
					want = 2
				}
				if got := net.count(s.path); got != want {
					t.Errorf("%s asked %d times in two builds, want %d", s.name, got, want)
				}
			}
		})
	}
}
