package provider

import (
	"context"
	"sync/atomic"
	"testing"
)

const (
	refetchRecord = "api4.thetvdb.com/v4/series/500/extended"
	refetchList   = "api4.thetvdb.com/v4/series/500/episodes/official/eng"
)

// sequelProvider is lifeProvider's finished TheTVDB series 500, which answers
// with season 2 added to its record and episode list once sequel is set.
func sequelProvider(t *testing.T, sequel *atomic.Bool) (*Provider, *fakeNet, string) {
	t.Helper()
	p, n, dir := lifeProvider(t, "1999-10-20", "")
	orig := n.answer
	n.answer = func(path string, q map[string][]string) (int, string) {
		if sequel.Load() {
			switch path {
			case refetchList:
				return 200, `{"data":{"episodes":[
					{"id":11,"seasonNumber":1,"number":1,"name":"TVDB One","aired":"1999-10-20"},
					{"id":12,"seasonNumber":1,"number":2,"name":"TVDB Two","aired":"1999-10-20"},
					{"id":21,"seasonNumber":2,"number":1,"name":"Sequel One","aired":"2001-01-05"}]},"links":{"next":null}}`
			case refetchRecord:
				return 200, `{"data":{"firstAired":"1999-04-01","seasons":[{"id":501,"number":1,"type":{"type":"official"}},{"id":502,"number":2,"type":{"type":"official"}}]}}`
			}
		}
		return orig(path, q)
	}
	return p, n, dir
}

// When Plex asks for a season that a finished series' cached data lacks (a
// sequel TheTVDB added since), the series is downloaded again, its record and
// its episode list once each, and the season is answered with its episodes.
// A second ask the same day for a season still missing downloads nothing.
func TestSeasonMatchRefetchesAFinishedSeries(t *testing.T) {
	const record, list = refetchRecord, refetchList
	two, three := 2, 3
	for _, c := range []struct {
		name string
		mode string
		r    MatchRequest
	}{
		{"by the file name's tag", "tvdb", MatchRequest{Type: 3, ParentTitle: "Show", Index: &two, IncludeChildren: 1,
			Filename: "/anime/Show [tvdb-500]/Season 2/Show - 01.mkv"}},
		{"by the show's GUID", "tvdb", MatchRequest{Type: 3, ParentTitle: "No Such Title", Index: &two, IncludeChildren: 1,
			GUID: Modes["tvdb"].GUID("show", "tvdb-500")}},
		{"/auto, by the file name's tag", "auto", MatchRequest{Type: 3, ParentTitle: "Show", Index: &two, IncludeChildren: 1,
			Filename: "/anime/Show [tvdb-500]/Season 2/Show - 01.mkv"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			var sequel atomic.Bool
			p, n, dir := sequelProvider(t, &sequel)
			if _, err := p.show(ctx, "tvdb-500"); err != nil {
				t.Fatal(err)
			}
			p.tvdb.WaitIdle()
			backdateTree(t, dir, 10*day)
			sequel.Store(true)

			items, err := p.Match(ctx, Modes[c.mode], c.r)
			if err != nil || len(items) != 1 || items[0].Index == nil || *items[0].Index != 2 {
				t.Fatalf("season 2: %+v, %v; want the season", items, err)
			}
			if kids := items[0].Children; kids == nil || len(kids.Metadata) != 1 || kids.Metadata[0].Title != "Sequel One" {
				t.Errorf("season 2's episodes: %+v, want Sequel One", kids)
			}
			if n.count(record) != 2 || n.count(list) != 2 {
				t.Errorf("series record asked %d times, list %d; want 2 each (the build, then the second download)", n.count(record), n.count(list))
			}

			missing := c.r
			missing.Index = &three
			asked := n.count(record) + n.count(list)
			items, err = p.Match(ctx, Modes[c.mode], missing)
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

// Plex sends its two season requests for a new season's file close together,
// and both can hold the old model. The one that downloads again builds the
// new show; the other, whose Refetch says no, must still answer with the new
// show, not with the old one's missing season.
func TestRefetchSeriesJoinsTheDownloadAnotherStarted(t *testing.T) {
	ctx := context.Background()
	var sequel atomic.Bool
	p, n, dir := sequelProvider(t, &sequel)
	old, err := p.show(ctx, "tvdb-500")
	if err != nil {
		t.Fatal(err)
	}
	p.tvdb.WaitIdle()
	backdateTree(t, dir, 10*day)
	sequel.Store(true)
	if old.hasSeason(2) {
		t.Fatal("the old show has season 2")
	}

	two := 2
	items, err := p.Match(ctx, Modes["tvdb"], MatchRequest{Type: 3, ParentTitle: "Show", Index: &two,
		Filename: "/anime/Show [tvdb-500]/Season 2/Show - 01.mkv"})
	if err != nil || len(items) != 1 {
		t.Fatalf("the first request: %+v, %v; want season 2", items, err)
	}
	asked := n.count(refetchRecord) + n.count(refetchList)

	s, err := p.refetchSeries(ctx, "tvdb-500", old, 2)
	if err != nil || s == old || !s.hasSeason(2) {
		t.Fatalf("the second request: the old show %t, error %v; want the new show with season 2", s == old, err)
	}
	if got := n.count(refetchRecord) + n.count(refetchList); got != asked {
		t.Errorf("the second request downloaded %d more times, want 0", got-asked)
	}
	p.tvdb.WaitIdle()
}
