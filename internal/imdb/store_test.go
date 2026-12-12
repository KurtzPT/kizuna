package imdb

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"kizuna/internal/fetch"
)

const episodeFile = "tconst\tparentTconst\tseasonNumber\tepisodeNumber\n" +
	"tt10\ttt1\t1\t2\n" +
	"tt9\ttt1\t1\t1\n" +
	"tt11\ttt1\t\\N\t\\N\n" +
	"tt12\ttt1\t2\t\\N\n" +
	"broken line\n" +
	"tt13\ttt1\tx\t1\n" +
	"tt20\ttt2\t1\t1\n" +
	"tt90\tttNOTWANTED\t1\t1\n"

const ratingsFile = "tconst\taverageRating\tnumVotes\n" +
	"tt1\t8.5\t1000\n" +
	"tt2\t7.0\t0\n" + // no votes: no score
	"tt9\t7.5\t10\n" +
	"tt10\t6.9\t50\n" +
	"tt11\t5.0\t20\n" +
	"tt20\t0.0\t0\n" +
	"tt90\t9.9\t99\n" +
	"tt1000\t1.0\t5\n" +
	"short\t1\n" +
	"tt91\tabc\t1\n"

func gzipped(t *testing.T, s string) []byte {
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

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// server is IMDb's fake: a body and an ETag per URL, honouring If-None-Match.
type server struct {
	mu       sync.Mutex
	body     map[string][]byte
	etag     map[string]string
	fail     map[string]bool
	requests []string
}

func newServer(t *testing.T, ratings, episodes string) *server {
	return &server{
		body: map[string][]byte{ratingsURL: gzipped(t, ratings), episodesURL: gzipped(t, episodes)},
		etag: map[string]string{ratingsURL: `"r1"`, episodesURL: `"e1"`},
		fail: map[string]bool{},
	}
}

func (s *server) set(url string, body []byte, etag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body[url], s.etag[url] = body, etag
}

func (s *server) setFail(url string, fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[url] = fail
}

func (s *server) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	url := r.URL.String()
	s.requests = append(s.requests, url)
	h := http.Header{"Etag": {s.etag[url]}}
	switch {
	case s.fail[url]:
		return &http.Response{StatusCode: 503, Header: h, Body: io.NopCloser(strings.NewReader("down"))}, nil
	case r.Header.Get("If-None-Match") == s.etag[url]:
		return &http.Response{StatusCode: 304, Header: h, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(bytes.NewReader(s.body[url])), ContentLength: -1}, nil
}

func (s *server) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func newStore(t *testing.T, srv *server) *Store {
	c := fetch.New(t.TempDir())
	c.SetTransport(srv)
	return New(c)
}

func TestStoreBuildsOnlyTheWantedIDs(t *testing.T) {
	srv := newServer(t, ratingsFile, episodeFile)
	s := newStore(t, srv)
	if s.Index() != nil {
		t.Fatal("an index before the first Refresh")
	}
	if err := s.Refresh(context.Background(), []string{"tt2", "tt1", "tt404"}); err != nil {
		t.Fatal(err)
	}
	x := s.Index()
	if x == nil {
		t.Fatal("no index")
	}
	for id, want := range map[string]float64{"tt1": 8.5, "tt2": 0, "tt9": 0, "tt90": 0, "tt1000": 0, "tt404": 0} {
		if got := x.Score(id); got != want {
			t.Errorf("Score(%s) = %v, want %v (only wanted titles, and no votes is no score)", id, got, want)
		}
	}
	// Numbered episodes by (season, number), the others after, by id.
	var got []string
	for _, e := range x.Episodes("tt1") {
		got = append(got, e.ID)
	}
	if want := []string{"tt9", "tt10", "tt11", "tt12"}; !slices.Equal(got, want) {
		t.Errorf("episodes of tt1: %v, want %v (a broken line is skipped)", got, want)
	}
	eps := x.Episodes("tt1")
	if eps[0].Score != 7.5 || eps[1].Score != 6.9 || eps[2].Season != -1 || eps[2].Number != -1 || eps[3].Season != 2 || eps[3].Number != -1 {
		t.Errorf("episodes %+v", eps)
	}
	if e := x.Episodes("tt2"); len(e) != 1 || e[0].Score != 0 {
		t.Errorf("tt2's episodes: %+v, want one without a score", e)
	}
	if x.Episodes("ttNOTWANTED") != nil {
		t.Error("an unwanted series is in the index")
	}
}

func TestNilIndexIsEmpty(t *testing.T) {
	var x *Index
	if x.Score("tt1") != 0 || x.Episodes("tt1") != nil {
		t.Error("a nil index gave something")
	}
}

// A nil Store is IMDb's scores off: ready, no index, nothing refreshed.
func TestNilStore(t *testing.T) {
	var s *Store
	select {
	case <-s.Ready():
	default:
		t.Error("a nil store isn't ready")
	}
	if s.Index() != nil || s.Refresh(context.Background(), []string{"tt1"}) != nil {
		t.Error("a nil store gave something")
	}
}

func TestStoreRebuildsOnlyWhenSomethingChanged(t *testing.T) {
	ctx := context.Background()
	srv := newServer(t, ratingsFile, episodeFile)
	s := newStore(t, srv)
	if err := s.Refresh(ctx, []string{"tt1"}); err != nil {
		t.Fatal(err)
	}
	first := s.Index()
	// Nothing changed: two 304s, the same index.
	if err := s.Refresh(ctx, []string{"tt1"}); err != nil {
		t.Fatal(err)
	}
	if s.Index() != first || srv.count() != 4 {
		t.Fatalf("rebuilt without a change (same index %v), %d requests", s.Index() == first, srv.count())
	}
	// The wanted ids changed.
	if err := s.Refresh(ctx, []string{"tt2", "tt1"}); err != nil {
		t.Fatal(err)
	}
	second := s.Index()
	if second == first || second.Episodes("tt2") == nil {
		t.Fatal("not rebuilt for the new wanted id")
	}
	if first.Episodes("tt2") != nil {
		t.Error("the old index changed under its readers")
	}
	// A new ratings file.
	srv.set(ratingsURL, gzipped(t, strings.Replace(ratingsFile, "tt1\t8.5", "tt1\t9.1", 1)), `"r2"`)
	if err := s.Refresh(ctx, []string{"tt2", "tt1"}); err != nil {
		t.Fatal(err)
	}
	if third := s.Index(); third == second || third.Score("tt1") != 9.1 || second.Score("tt1") != 8.5 {
		t.Errorf("new ratings: %v, then %v", second.Score("tt1"), s.Index().Score("tt1"))
	}
}

func TestStoreKeepsTheOldIndexWhenADownloadFails(t *testing.T) {
	ctx := context.Background()
	for name, bad := range map[string]func(*testing.T, *server){
		"server error": func(_ *testing.T, s *server) { s.setFail(episodesURL, true) },
		"truncated": func(t *testing.T, s *server) {
			b := gzipped(t, strings.Repeat("tt5\ttt1\t1\t3\n", 500))
			s.set(episodesURL, b[:len(b)/2], `"e2"`)
		},
		"not gzip": func(_ *testing.T, s *server) { s.set(episodesURL, []byte("<html>"), `"e2"`) },
	} {
		t.Run(name, func(t *testing.T) {
			srv := newServer(t, ratingsFile, episodeFile)
			s := newStore(t, srv)
			if err := s.Refresh(ctx, []string{"tt1"}); err != nil {
				t.Fatal(err)
			}
			first := s.Index()
			bad(t, srv)
			if err := s.Refresh(ctx, []string{"tt1"}); err == nil {
				t.Error("no error for a failed download")
			}
			if s.Index() != first {
				t.Error("the index changed")
			}
			// The file is still the old one: the next Refresh needs no download to build.
			srv.setFail(episodesURL, false)
			srv.set(episodesURL, gzipped(t, episodeFile), `"e1"`)
			if err := s.Refresh(ctx, []string{"tt1", "tt2"}); err != nil {
				t.Fatal(err)
			}
			if len(s.Index().Episodes("tt2")) != 1 {
				t.Error("the old file was lost")
			}
		})
	}
}

func TestStoreFirstDownloadFailing(t *testing.T) {
	srv := newServer(t, ratingsFile, episodeFile)
	srv.setFail(ratingsURL, true)
	s := newStore(t, srv)
	if err := s.Refresh(context.Background(), []string{"tt1"}); err == nil {
		t.Error("no error")
	}
	if s.Index() != nil {
		t.Error("an index from half the files")
	}
}

func TestStoreCancelledBuildKeepsTheOldIndex(t *testing.T) {
	srv := newServer(t, ratingsFile, episodeFile)
	s := newStore(t, srv)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Refresh(ctx, []string{"tt1"}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if s.Index() != nil {
		t.Error("an index from a cancelled build")
	}
}

func TestStoreOf(t *testing.T) {
	x := NewIndex(map[string]float64{"tt1": 8}, map[string][]Episode{"tt1": {ep(1, 2), ep(1, 1)}})
	s := StoreOf(x)
	<-s.Ready()
	if s.Index().Score("tt1") != 8 || s.Index().Episodes("tt1")[0].Number != 1 {
		t.Error("the index handed in isn't the one served")
	}
}

func TestLines(t *testing.T) {
	long := strings.Repeat("x", 200<<10)
	file := "a\tb\n" + "tt1\t5\n" + long + "\n" + "only\n" + "tt2\t6\r\n" + "tt3\t7" // last line without a break
	var got []string
	err := lines(context.Background(), bytes.NewReader(gzipped(t, file)), 2, func(c [][]byte) {
		got = append(got, string(c[0])+"="+string(c[1]))
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a=b", "tt1=5", "tt2=6", "tt3=7"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	cut := gzipped(t, strings.Repeat("tt1\t5\n", 1000))
	if err := lines(context.Background(), bytes.NewReader(cut[:len(cut)-8]), 2, func([][]byte) {}); err == nil {
		t.Error("a truncated file read without an error")
	}
}

func TestRows(t *testing.T) {
	row := func(s string) [][]byte {
		var c [][]byte
		for _, f := range strings.Split(s, "\t") {
			c = append(c, []byte(f))
		}
		return c
	}
	if _, _, season, num, ok := episodeRow(row(`tt1` + "\t" + `tt0` + "\t" + `\N` + "\t" + `3`)); !ok || season != -1 || num != 3 {
		t.Errorf("episode with \\N: %d %d %v", season, num, ok)
	}
	if _, _, _, _, ok := episodeRow(row("tconst\tparentTconst\tseasonNumber\tepisodeNumber")); ok {
		t.Error("the header parsed")
	}
	if _, score, ok := ratingRow(row("tt1\t7.5\t0")); !ok || score != 0 {
		t.Errorf("no votes: %v %v", score, ok)
	}
	if _, _, ok := ratingRow(row("tt1\tNaN\t5")); ok {
		t.Error("NaN parsed")
	}
}

// stalled is an IMDb that accepts each request and answers nothing until
// the request's context ends; asked gets a send for each request.
type stalled struct{ asked chan struct{} }

func (s stalled) RoundTrip(r *http.Request) (*http.Response, error) {
	s.asked <- struct{}{}
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// After a restart the index is built from the files on disk before IMDb is
// asked for anything: a stalled download doesn't keep the scores away.
func TestStoreBuildsFromDiskBeforeDownloading(t *testing.T) {
	dir := t.TempDir()
	c := fetch.New(dir)
	c.SetTransport(newServer(t, ratingsFile, episodeFile))
	if err := New(c).Refresh(context.Background(), []string{"tt1"}); err != nil {
		t.Fatal(err)
	}
	// A restart: a new store on the same files, and IMDb stalls.
	c = fetch.New(dir)
	imdbNet := stalled{asked: make(chan struct{}, 2)}
	c.SetTransport(imdbNet)
	s := New(c)
	select {
	case <-s.Ready():
		t.Fatal("ready before any Refresh")
	default:
	}
	ctx, cancel := context.WithCancel(context.Background())
	refreshed := make(chan error, 1)
	go func() { refreshed <- s.Refresh(ctx, []string{"tt1"}) }()
	<-s.Ready()
	<-imdbNet.asked // the download is under way, and stalled
	if s.Index().Score("tt1") != 8.5 {
		t.Error("no index from the files on disk while the download stalls")
	}
	cancel()
	<-refreshed
	if s.Index().Score("tt1") != 8.5 {
		t.Error("the stalled download dropped the index")
	}
}

// A new install has no files: Ready closes at once, without an index, while
// the first download runs.
func TestStoreWithoutFilesIsReadyAtOnce(t *testing.T) {
	c := fetch.New(t.TempDir())
	imdbNet := stalled{asked: make(chan struct{}, 2)}
	c.SetTransport(imdbNet)
	s := New(c)
	ctx, cancel := context.WithCancel(context.Background())
	refreshed := make(chan error, 1)
	go func() { refreshed <- s.Refresh(ctx, []string{"tt1"}) }()
	<-s.Ready()
	<-imdbNet.asked
	if s.Index() != nil {
		t.Error("an index without files")
	}
	cancel()
	<-refreshed
}

// The cache cleanup never deletes IMDb's files: the index is built from
// them, and a deleted one would be downloaded whole again.
func TestCacheCleanupKeepsTheFiles(t *testing.T) {
	for _, key := range []string{ratingsKey, episodesKey} {
		if !fetch.Kept(key) {
			t.Errorf("%s isn't on fetch's keep list", key)
		}
	}
}
