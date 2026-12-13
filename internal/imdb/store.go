package imdb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"kizuna/internal/fetch"
)

// The cache keys of IMDb's two files (both on fetch's keep list, which a
// test here checks) and where they come from.
const (
	ratingsKey  = "imdb/title.ratings.tsv.gz"
	episodesKey = "imdb/title.episode.tsv.gz"
	ratingsURL  = "https://datasets.imdbws.com/title.ratings.tsv.gz"
	episodesURL = "https://datasets.imdbws.com/title.episode.tsv.gz"
)

// Store owns IMDb's two files on disk and the index built from them. A nil
// Store is IMDb's scores off (SCORE_SOURCES doesn't list imdb): it is ready,
// has no index and refreshes nothing.
type Store struct {
	f     *fetch.Client
	cur   atomic.Pointer[Index]
	fixes atomic.Pointer[Fixes] // FixesFile, as it last loaded
	ready chan struct{}         // closed by the first Refresh, once it built from disk or had nothing to build from

	mu      sync.Mutex // one Refresh at a time; guards what follows
	started bool       // the first Refresh's build from disk is done
	wanted  []string   // what cur was built for
	changed bool       // a download replaced a file since cur was built
}

// New returns a Store that keeps its files in f's cache.
func New(f *fetch.Client) *Store { return &Store{f: f, ready: make(chan struct{})} }

// StoreOf returns a Store that serves x, ready, and is never refreshed: for
// tests that need an index and no files.
func StoreOf(x *Index) *Store {
	s := &Store{ready: closed}
	s.cur.Store(x)
	return s
}

var closed = func() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}()

// Ready is closed once the first Refresh has built the index from the files
// already on disk, or found a file missing (a new install: no index until
// the first download ends), or failed to build. It never waits for a
// download: show builds wait for it, and IMDb may be slow or stalled.
func (s *Store) Ready() <-chan struct{} {
	if s == nil {
		return closed
	}
	return s.ready
}

// SetFixes makes f the corrections Fix gives. Nil-safe: with IMDb's scores
// off they are not kept.
func (s *Store) SetFixes(f Fixes) {
	if s != nil {
		s.fixes.Store(&f)
	}
}

// Fix returns FixesFile's corrections for the IMDb series id; nil for none.
// Nil-safe.
func (s *Store) Fix(series string) *Fix {
	if s == nil {
		return nil
	}
	if f := s.fixes.Load(); f != nil {
		return (*f)[series]
	}
	return nil
}

// Index returns the current index; nil before the first one exists.
func (s *Store) Index() *Index {
	if s == nil {
		return nil
	}
	return s.cur.Load()
}

// Refresh builds the index for wanted, the mapping's IMDb ids as
// mapping.Lists.IMDbIDs gives them (sorted, no repeats). The first time, it
// builds from the files on disk before it asks IMDb for anything, then
// closes Ready. Then it downloads each file whose ETag changed, and builds
// again when there is no index yet, a download replaced a file, or wanted
// changed. An index is built apart and swapped in whole; a failed download
// or build keeps the old file and the old index. Called again with nothing
// changed, it only asks IMDb for 304s.
func (s *Store) Refresh(ctx context.Context, wanted []string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	if !s.started {
		s.started = true
		func() {
			defer close(s.ready) // a panic too: show builds must not wait for a refresh that ended
			errs = append(errs, s.rebuild(ctx, wanted))
		}()
	}
	for _, d := range [...]struct{ url, key string }{{ratingsURL, ratingsKey}, {episodesURL, episodesKey}} {
		changed, err := s.f.DownloadFile(ctx, d.url, d.key)
		if err != nil {
			errs = append(errs, fmt.Errorf("imdb: %w", err))
		} else if changed {
			s.changed = true
			slog.Info("imdb: downloaded", "file", d.key)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.cur.Load() == nil || s.changed || !slices.Equal(wanted, s.wanted) {
		errs = append(errs, s.rebuild(ctx, wanted))
	}
	return errors.Join(errs...)
}

// rebuild builds the index for wanted from the files on disk and swaps it
// in. With a file missing there is nothing to build from: no index, and no
// error (the download says why).
func (s *Store) rebuild(ctx context.Context, wanted []string) error {
	for _, key := range [...]string{ratingsKey, episodesKey} {
		if _, ok := s.f.CachedAt(key); !ok {
			return nil
		}
	}
	start := time.Now()
	x, err := s.build(ctx, wanted)
	if err != nil {
		return fmt.Errorf("imdb: building the index (the old one stays): %w", err)
	}
	s.cur.Store(x)
	s.wanted, s.changed = wanted, false
	slog.Info("imdb: index built", "titles", len(x.titles), "series", len(x.series), "took", time.Since(start).Round(time.Millisecond))
	return nil
}

// build reads the episode file (rows whose parent is wanted), then the
// ratings of the wanted ids and of those episodes.
func (s *Store) build(ctx context.Context, wanted []string) (*Index, error) {
	want := make(map[string]struct{}, len(wanted))
	for _, id := range wanted {
		want[id] = struct{}{}
	}
	series := map[string][]Episode{}
	if err := readFile(ctx, s.f.Path(episodesKey), 4, func(c [][]byte) {
		id, parent, season, num, ok := episodeRow(c)
		if !ok {
			return
		}
		if _, ok := want[string(parent)]; !ok {
			return
		}
		key := string(parent)
		series[key] = append(series[key], Episode{ID: string(id), Season: season, Number: num})
	}); err != nil {
		return nil, fmt.Errorf("%s: %w", episodesKey, err)
	}
	// The slices don't grow any more: the ratings can point into them.
	byID := map[string]*Episode{}
	for id, eps := range series {
		series[id] = sortEpisodes(slices.Clip(eps))
		for i := range series[id] {
			byID[series[id][i].ID] = &series[id][i]
		}
	}
	titles := make(map[string]float64, len(wanted))
	if err := readFile(ctx, s.f.Path(ratingsKey), 3, func(c [][]byte) {
		id, score, ok := ratingRow(c)
		if !ok || score == 0 {
			return
		}
		if _, ok := want[string(id)]; ok {
			titles[string(id)] = score
		}
		if e := byID[string(id)]; e != nil {
			e.Score = score
		}
	}); err != nil {
		return nil, fmt.Errorf("%s: %w", ratingsKey, err)
	}
	return &Index{titles: titles, series: series}, nil
}

func readFile(ctx context.Context, path string, cols int, each func([][]byte)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	err = lines(ctx, f, cols, each)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("cut off: %w", err)
	}
	return err
}
