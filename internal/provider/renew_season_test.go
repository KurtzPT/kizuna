package provider

import (
	"context"
	"sync/atomic"
	"testing"

	"kizuna/internal/fetch"
	"kizuna/internal/sources"
)

// renewProvider is a provider with TheTVDB series 500, finished long ago, that
// answers with season 1, and with season 2 once sequel is set. Its TheTVDB
// cache is in the returned folder.
func renewProvider(t *testing.T, sequel *atomic.Bool) (*Provider, *fakeNet, string) {
	t.Helper()
	n := &fakeNet{answer: func(path string, q map[string][]string) (int, string) {
		switch path {
		case "api4.thetvdb.com/v4/series/500/episodes/official/eng":
			eps := `{"id":11,"seasonNumber":1,"number":1,"name":"TVDB One","aired":"1999-10-20"},
				{"id":12,"seasonNumber":1,"number":2,"name":"TVDB Two","aired":"1999-10-20"}`
			if sequel.Load() {
				eps += `,{"id":21,"seasonNumber":2,"number":1,"name":"Sequel One","aired":"2001-01-05"}`
			}
			return 200, `{"data":{"episodes":[` + eps + `]},"links":{"next":null}}`
		case "api4.thetvdb.com/v4/series/500/extended":
			seasons := `{"id":501,"number":1,"type":{"type":"official"}}`
			if sequel.Load() {
				seasons += `,{"id":502,"number":2,"type":{"type":"official"}}`
			}
			return 200, `{"data":{"firstAired":"1999-04-01","seasons":[` + seasons + `]}}`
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
	f.ThrottleAll(0)
	return p, n, dir
}

// When Plex asks for a season that a finished series' cached data lacks (a
// sequel TheTVDB added since), the series is downloaded again, its record and
// its episode list once each, and the season is answered with its episodes.
// A second ask the same day for a season still missing downloads nothing.
func TestSeasonMatchRenewsAFinishedSeries(t *testing.T) {
	const record = "api4.thetvdb.com/v4/series/500/extended"
	const list = "api4.thetvdb.com/v4/series/500/episodes/official/eng"
	two, three := 2, 3
	for _, c := range []struct {
		name string
		r    MatchRequest
	}{
		{"by the file name's tag", MatchRequest{Type: 3, ParentTitle: "Show", Index: &two, IncludeChildren: 1,
			Filename: "/anime/Show [tvdb-500]/Season 2/Show - 01.mkv"}},
		{"by the show's GUID", MatchRequest{Type: 3, ParentTitle: "No Such Title", Index: &two, IncludeChildren: 1,
			GUID: Modes["tvdb"].GUID("show", "tvdb-500")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			var sequel atomic.Bool
			p, n, dir := renewProvider(t, &sequel)
			if _, err := p.show(ctx, "tvdb-500"); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			backdateTree(t, dir, 10*day)
			sequel.Store(true)

			items, err := p.Match(ctx, Modes["tvdb"], c.r)
			if err != nil || len(items) != 1 || items[0].Index == nil || *items[0].Index != 2 {
				t.Fatalf("season 2: %+v, %v; want the season", items, err)
			}
			if kids := items[0].Children; kids == nil || len(kids.Metadata) != 1 || kids.Metadata[0].Title != "Sequel One" {
				t.Errorf("season 2's episodes: %+v, want Sequel One", kids)
			}
			if n.count(record) != 2 || n.count(list) != 2 {
				t.Errorf("series record asked %d times, list %d; want 2 each (the build, then the renewal)", n.count(record), n.count(list))
			}

			missing := c.r
			missing.Index = &three
			asked := n.count(record) + n.count(list)
			items, err = p.Match(ctx, Modes["tvdb"], missing)
			if err != nil || len(items) != 0 {
				t.Errorf("season 3: %+v, %v; want no match", items, err)
			}
			if got := n.count(record) + n.count(list); got != asked {
				t.Errorf("a second missing season the same day downloaded %d more times, want 0", got-asked)
			}
			p.tvdb.WaitIdle()
		})
	}
}
