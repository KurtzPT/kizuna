package sources

import (
	"context"
	"testing"
)

// Renew lets a series that Plex asked a season of, and whose cached data
// lacks it, be downloaded again: its extended record and its episode list,
// once each, at most once a day per series. Nothing else is asked, and the
// memos (the decoded record and pages, kept by file time) don't serve the
// old copy.
func TestTVDBRenewDownloadsTheSeriesAgain(t *testing.T) {
	const (
		record = v4 + "/series/9/extended"
		page0  = v4 + "/series/9/episodes/official/eng?page=0"
		one    = `{"data":{"firstAired":"1999-04-01","seasons":[{"id":501,"number":1,"type":{"type":"official"}}]}}`
		two    = `{"data":{"firstAired":"1999-04-01","seasons":[{"id":501,"number":1,"type":{"type":"official"}},{"id":502,"number":2,"type":{"type":"official"}}]}}`
		list1  = `{"data":{"episodes":[{"id":1,"seasonNumber":1,"number":1,"aired":"1999-10-01"}]},"links":{"next":null}}`
		list2  = `{"data":{"episodes":[{"id":1,"seasonNumber":1,"number":1,"aired":"1999-10-01"},
			{"id":2,"seasonNumber":2,"number":1,"aired":"1999-11-01"}]},"links":{"next":null}}`
	)
	ctx := context.Background()
	dir := t.TempDir()
	answers := map[string]string{v4 + "/login": `{"data":{"token":"t4"}}`, record: one, page0: list1}
	tv, n := lifeTVDB(dir, answers, "v4key", "")
	seasons := func() int {
		t.Helper()
		_, ids, err := tv.DetailsAndSeasons(ctx, 9, Finished)
		if err != nil {
			t.Fatal(err)
		}
		return len(ids)
	}
	episodes := func() int {
		t.Helper()
		eps, ph, err := tv.Episodes(ctx, 9)
		if err != nil || ph != Finished {
			t.Fatalf("Episodes: %v, %v; want finished", ph, err)
		}
		return len(eps)
	}
	if seasons() != 1 || episodes() != 1 {
		t.Fatal("the first build should find season 1 and its episode")
	}
	backdateAll(t, dir, 5*day)
	// Read once more, so the memos hold the old copies at their old file times.
	if seasons() != 1 || episodes() != 1 || len(n.asked) != 3 { // login, record, page
		t.Fatalf("a finished series 5 days old: asked %v, want no new request", n.asked)
	}

	n.mu.Lock()
	answers[record], answers[page0] = two, list2
	n.mu.Unlock()
	if seasons() != 1 || episodes() != 1 {
		t.Fatal("before Renew, the cached copy answers")
	}
	if !tv.Renew(9) {
		t.Fatal("Renew(9): false, want true the first time")
	}
	if got := seasons(); got != 2 {
		t.Errorf("after Renew, DetailsAndSeasons lists %d seasons, want 2 (the memo served the old record?)", got)
	}
	if got := episodes(); got != 2 {
		t.Errorf("after Renew, Episodes lists %d episodes, want 2 (the memo served the old page?)", got)
	}
	if n.count(record) != 2 || n.count(page0) != 2 {
		t.Errorf("record asked %d times, list %d; want 2 each (one in the build, one renewed)", n.count(record), n.count(page0))
	}

	asked := len(n.asked)
	if seasons() != 2 || episodes() != 2 || len(n.asked) != asked {
		t.Errorf("a read right after the download asked %v, want nothing", n.asked[asked:])
	}
	if tv.Renew(9) {
		t.Error("Renew(9) again the same day: true, want false")
	}
	if !tv.Renew(10) {
		t.Error("Renew(10): false, want true (another series)")
	}
}
