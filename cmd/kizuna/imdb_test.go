package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"kizuna/internal/fetch"
	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
)

// IMDb's files, as the fake serves them: one wanted series with an episode.
const (
	fakeEpisodes = "tconst\tparentTconst\tseasonNumber\tepisodeNumber\ntt2\ttt1\t1\t1\n"
	fakeRatings  = "tconst\taverageRating\tnumVotes\ntt1\t8.5\t100\ntt2\t7.5\t10\n"
)

func gzipText(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// imdbNet is IMDb's server: every request is counted and told on asked.
type imdbNet struct {
	t     *testing.T
	mu    sync.Mutex
	n     int
	asked chan struct{} // a send for each request (buffered, so the fake never blocks)
	fail  bool
	boom  bool // a panic in the transport
	stall bool // no answer until the request's context ends
}

func (s *imdbNet) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.n++
	fail, boom, stall := s.fail, s.boom, s.stall
	s.mu.Unlock()
	s.asked <- struct{}{}
	if boom {
		panic("boom")
	}
	if stall {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	body := fakeRatings
	if strings.Contains(r.URL.Path, "episode") {
		body = fakeEpisodes
	}
	if fail {
		return &http.Response{StatusCode: 503, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("down"))}, nil
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Etag": {`"x"`}}, Body: io.NopCloser(bytes.NewReader(gzipText(s.t, body))), ContentLength: -1}, nil
}

func newIMDbNet(t *testing.T) (*imdbNet, *fetch.Client) {
	t.Helper()
	n := &imdbNet{t: t, asked: make(chan struct{}, 100)}
	f := fetch.New(t.TempDir())
	f.SetTransport(n)
	return n, f
}

func mappingWith(imdbID string) *mapping.Lists {
	l := &mapping.Lists{}
	l.SetForTest(map[int]mapping.Entry{1: {AID: 1, IMDB: imdbID}})
	return l
}

// A refresh downloads IMDb's files and builds the index for the mapping's
// IMDb ids, and again when the mapping loads after a first refresh without
// it.
func TestRefreshIMDbBuildsForTheMapping(t *testing.T) {
	_, f := newIMDbNet(t)
	store := imdb.New(f)
	if !refreshIMDb(context.Background(), store, &mapping.Lists{}) || store.Index().Score("tt1") != 0 {
		t.Fatalf("an unloaded mapping: index %v, want one without tt1", store.Index())
	}
	if !refreshIMDb(context.Background(), store, mappingWith("tt1")) {
		t.Fatal("refresh failed")
	}
	x := store.Index()
	if x.Score("tt1") != 8.5 || len(x.Episodes("tt1")) != 1 || x.Episodes("tt1")[0].Score != 7.5 {
		t.Errorf("index: show %v, episodes %+v", x.Score("tt1"), x.Episodes("tt1"))
	}
}

// A refresh that failed with no index to show for it asks to be tried again
// soon; once an index exists the mapping's daily load asks again. A panic
// is logged and ends only that refresh.
func TestRefreshIMDbFailures(t *testing.T) {
	n, f := newIMDbNet(t)
	store := imdb.New(f)
	n.fail = true
	if refreshIMDb(context.Background(), store, mappingWith("tt1")) {
		t.Error("a failed first download: want a retry")
	}
	n.fail = false
	if !refreshIMDb(context.Background(), store, mappingWith("tt1")) || store.Index() == nil {
		t.Fatal("the retry failed")
	}
	n.fail = true
	if !refreshIMDb(context.Background(), store, mappingWith("tt1")) {
		t.Error("a failure with an index: want no hourly retry")
	}
	if store.Index() == nil {
		t.Error("the failure dropped the index")
	}

	n, f = newIMDbNet(t)
	n.boom = true
	if !refreshIMDb(context.Background(), imdb.New(f), mappingWith("tt1")) {
		t.Error("a panic: want it recovered, with no retry")
	}
}

// A kick runs a refresh; one that failed with no index runs again when the
// retry time comes, and not before; one that worked waits for the next kick.
// The loop ends with the context.
func TestIMDbLoop(t *testing.T) {
	old := after
	t.Cleanup(func() { after = old })
	retry := make(chan time.Time)
	var waited []time.Duration
	after = func(d time.Duration) <-chan time.Time {
		waited = append(waited, d)
		return retry
	}
	ran, result := make(chan struct{}), make(chan bool)
	refresh := func() bool { ran <- struct{}{}; return <-result }
	ctx, cancel := context.WithCancel(context.Background())
	kicks := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		imdbLoop(ctx, refresh, kicks)
	}()
	kicks <- struct{}{}
	<-ran
	result <- false // failed, no index: the retry is armed
	retry <- time.Time{}
	<-ran
	result <- true // worked: nothing more until a kick
	kicks <- struct{}{}
	<-ran
	result <- true
	cancel()
	<-done
	if len(waited) != 1 || waited[0] != imdbRetry {
		t.Errorf("retries armed: %v, want one of %v", waited, imdbRetry)
	}
}

// A kick refreshes the store on keepIMDb's goroutine: its Ready closes. IMDb
// stalls, so once the test cancels the refresh nothing is written and no
// retry is armed.
func TestKeepIMDbRefreshes(t *testing.T) {
	n, f := newIMDbNet(t)
	n.stall = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := imdb.New(f)
	refresh := keepIMDb(ctx, store, mappingWith("tt1"))
	select {
	case <-store.Ready():
		t.Fatal("ready before any refresh")
	default:
	}
	refresh()
	<-store.Ready()
	<-n.asked // the refresh is downloading
}
