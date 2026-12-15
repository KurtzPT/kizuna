package provider

import (
	"net/http/httptest"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"kizuna/internal/imdb"
)

// With the match reports off, their hooks must cost nothing: a request
// allocates no more than it did before the reports existed. The budgets
// were those counts (Go 1.27), lowered since by changes that saved
// allocations, and raised only where the maintainer agreed a change needs
// more (the builds: TheTVDB's and TheMovieDb's show values fetched ahead;
// each episode crew name's key for its photo), to the measured counts and
// no higher. A Go upgrade may move them: then run this test under the new
// Go on the commit that last set the budgets (git log -L on the budget lines
// below finds it) and take its counts. Everything is cached (a download's
// timers vary) and the GC is off (it empties the sync.Pools): the counts are
// steady, except that a build's parallel fetches now and then cost one more.
// Take the highest count of a few hundred runs of the whole package (-count;
// -v prints each), and of CI's allocation budget step, which runs it so:
// after the package's other tests this test counts one more than alone.
// The Windows budgets are retaken on a Windows machine: the highest of a few
// runs of go test -count=1 -v ./internal/provider.
func TestReportsOffAllocs(t *testing.T) {
	defaultLists(t)
	if raceEnabled {
		t.Skip("allocation counts are off under the race detector")
	}
	// The default scores are on: TheMovieDb's, from testSeries, for the show
	// and each episode, and IMDb's, from a small index of the fixture series
	// (imdbTestIndex) with two anchors in TheTVDB's records, and TheTVDB's
	// episodes aired (withAirDates): the matcher runs.
	p := newTestProvider(t, &fakeNet{answer: withAirDates(withIMDbRecords(testAnchors, func(path string, q map[string][]string) (int, string) {
		switch path {
		case "api4.thetvdb.com/v4/series/500/extended", "api4.thetvdb.com/v4/series/500/artworks",
			"api4.thetvdb.com/v4/series/500/translations/eng": // the series text, fetched ahead with the defaults
			return 200, `{"data":{}}` // cached, unlike a 404: no download, no throttle wait
		}
		return testSeries(path, q)
	}))})
	p.now = func() time.Time { return imdbToday }
	p.lists.SetForTest(imdbMapping(imdbSeries))
	p.imdb = imdb.StoreOf(imdbTestIndex())
	serve := func(method, path, body string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr, req.Host = "127.0.0.1:1234", "kizuna:32600"
		p.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
	show := func() { serve("GET", "/tvdb/library/metadata/tvdb-500", "") }
	anidbShow := func() { serve("GET", "/anidb/library/metadata/anidb-100", "") }
	// A later /anidb entry whose first episode has no IMDb anchor: its build
	// walks walkRecords records in two calls, the most edgeAnchors asks a side.
	walker, walkNet := walkCase{records: map[int]int{202: 11}}.provider(t)
	walkAnswer := walkNet.answer
	walkNet.answer = func(path string, q map[string][]string) (int, string) {
		switch path {
		case "api4.thetvdb.com/v4/series/500/extended", "api4.thetvdb.com/v4/series/500/artworks",
			"api4.thetvdb.com/v4/series/500/translations/eng":
			return 200, `{"data":{}}`
		}
		return walkAnswer(path, q)
	}
	walkShow := func() {
		req := httptest.NewRequest("GET", "/anidb/library/metadata/anidb-200", nil)
		req.RemoteAddr, req.Host = "127.0.0.1:1234", "kizuna:32600"
		walker.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
	show() // fills the cache
	anidbShow()
	walkShow()
	if got := walkedRecords(walkNet); len(got) != walkRecords {
		t.Fatalf("the later entry's build walked %v, want %d records", got, walkRecords)
	}
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	cases := []struct {
		name          string
		budget        float64
		windowsBudget float64
		run           func()
	}{
		{"show from memory", 135, 0, show},
		{"match", 180, 0, func() { serve("POST", "/tvdb/library/metadata/matches", `{"type":2,"title":"Kizuna Test"}`) }},
		{"show build", 548, 0, func() {
			p.mu.Lock()
			clear(p.shows)
			p.mu.Unlock()
			show()
		}},
		{"anidb show build", 524, 0, func() {
			p.mu.Lock()
			clear(p.shows)
			p.mu.Unlock()
			anidbShow()
		}},
		{"anidb later entry build, walking", 342, 357, func() {
			walker.mu.Lock()
			clear(walker.shows)
			walker.mu.Unlock()
			walkShow()
		}},
	}
	for _, c := range cases {
		budget := c.budget
		if runtime.GOOS == "windows" && c.windowsBudget != 0 {
			budget = c.windowsBudget
		}
		got := testing.AllocsPerRun(5, c.run)
		t.Logf("%s: %.0f allocations, budget %.0f", c.name, got, budget)
		if got > budget {
			t.Errorf("%s: %.0f allocations, want at most %.0f", c.name, got, budget)
		}
	}
}
