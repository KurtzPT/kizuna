package sources

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Refetch lets a series that Plex asked a season of, and whose cached data
// lacks it, be downloaded again: its extended record and its episode list,
// once each, at most once a day per series. Nothing else is asked, and the
// memos (the decoded record and pages, kept by file time) don't serve the
// old copy.
func TestTVDBRefetchDownloadsTheSeriesAgain(t *testing.T) {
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
	if seasons() != 1 || episodes() != 1 || !slices.Equal(n.asked, []string{v4 + "/login", record, page0}) {
		t.Fatalf("a finished series 5 days old: asked %v, want only the first build's login, record and page", n.asked)
	}

	n.mu.Lock()
	answers[record], answers[page0] = two, list2
	n.mu.Unlock()
	if seasons() != 1 || episodes() != 1 {
		t.Fatal("before Refetch, the cached copy answers")
	}
	if !tv.Refetch(9) {
		t.Fatal("Refetch(9): false, want true the first time")
	}
	if got := seasons(); got != 2 {
		t.Errorf("after Refetch, DetailsAndSeasons lists %d seasons, want 2 (the memo served the old record?)", got)
	}
	if got := episodes(); got != 2 {
		t.Errorf("after Refetch, Episodes lists %d episodes, want 2 (the memo served the old page?)", got)
	}
	if n.count(record) != 2 || n.count(page0) != 2 {
		t.Errorf("record asked %d times, list %d; want 2 each (one in the build, one downloaded again)", n.count(record), n.count(page0))
	}

	asked := len(n.asked)
	if seasons() != 2 || episodes() != 2 || len(n.asked) != asked {
		t.Errorf("a read right after the download asked %v, want nothing", n.asked[asked:])
	}
	if tv.Refetch(9) {
		t.Error("Refetch(9) again the same day: true, want false")
	}
	if !tv.Refetch(10) {
		t.Error("Refetch(10): false, want true (another series)")
	}
}

// A note older than a day caps nothing: the series is not downloaded again
// by it, whatever the age of its files.
func TestTVDBRefetchNoteExpiresAfterADay(t *testing.T) {
	const (
		record = v4 + "/series/9/extended"
		page0  = v4 + "/series/9/episodes/official/eng?page=0"
	)
	ctx := context.Background()
	dir := t.TempDir()
	answers := map[string]string{v4 + "/login": `{"data":{"token":"t4"}}`,
		record: `{"data":{"firstAired":"1999-04-01","seasons":[{"id":501,"number":1,"type":{"type":"official"}}]}}`,
		page0:  `{"data":{"episodes":[{"id":1,"seasonNumber":1,"number":1,"aired":"1999-10-01"}]},"links":{"next":null}}`}
	tv, n := lifeTVDB(dir, answers, "v4key", "")
	read := func() {
		t.Helper()
		if _, _, err := tv.DetailsAndSeasons(ctx, 9, Finished); err != nil {
			t.Fatal(err)
		}
		if _, _, err := tv.Episodes(ctx, 9); err != nil {
			t.Fatal(err)
		}
	}
	read()
	backdateAll(t, dir, 5*day)
	if !tv.Refetch(9) {
		t.Fatal("Refetch(9): false, want true")
	}
	read()
	tv.refetchMu.Lock()
	tv.refetched[9] = time.Now().Add(-refetchEvery - time.Minute)
	tv.refetchMu.Unlock()
	backdateAll(t, dir, 5*day)
	asked := len(n.asked)
	read()
	if len(n.asked) != asked {
		t.Errorf("a note over a day old: asked %v, want nothing", n.asked[asked:])
	}
}
