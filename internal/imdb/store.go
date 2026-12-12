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

// The cache keys of IMDb's two files (both on fetch's keep list) and where
// they come from.
const (
	ratingsKey  = "imdb/title.ratings.tsv.gz"
	episodesKey = "imdb/title.episode.tsv.gz"
	ratingsURL  = "https://datasets.imdbws.com/title.ratings.tsv.gz"
	episodesURL = "https://datasets.imdbws.com/title.episode.tsv.gz"
)

// stamp identifies the bytes of a file on disk.
type stamp struct{ size, at int64 }

// Store owns IMDb's two files on disk and the index built from them.
type Store struct {
	f       *fetch.Client
	enabled bool
	cur     atomic.Pointer[Index]

	mu      sync.Mutex // one Refresh at a time; guards what follows
	wanted  []string   // sorted: what cur was built for
	ratings stamp      // and from
	episode stamp
	dirty   bool // a file was downloaded since the last build
}

// New returns a Store. enabled: SCORE_SOURCES lists imdb; without it the
// store downloads and builds nothing.
func New(f *fetch.Client, enabled bool) *Store { return &Store{f: f, enabled: enabled} }

// Index returns the current index; nil before the first one exists.
func (s *Store) Index() *Index { return s.cur.Load() }

// SetForTest hands the store an index, as if built from files.
func (s *Store) SetForTest(x *Index) { s.cur.Store(x) }

// Refresh downloads each file when IMDb's ETag changed, then rebuilds the
// index when a file or the wanted ids changed. The index is built apart and
// swapped in whole. A failed download keeps the old file and the old index.
// Idempotent: called again with nothing changed, it only asks IMDb for 304s.
func (s *Store) Refresh(ctx context.Context, wanted []string) error {
	if !s.enabled {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, d := range [...]struct{ url, key string }{{ratingsURL, ratingsKey}, {episodesURL, episodesKey}} {
		changed, err := s.f.DownloadFile(ctx, d.url, d.key)
		if err != nil {
			errs = append(errs, fmt.Errorf("imdb: %w", err))
		} else if changed {
			s.dirty = true
			slog.Info("imdb: downloaded", "file", d.key)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	wanted = slices.Compact(slices.Sorted(slices.Values(wanted)))
	ratings, ok1 := s.stampOf(ratingsKey)
	episode, ok2 := s.stampOf(episodesKey)
	if !ok1 || !ok2 {
		return errors.Join(errs...) // nothing to build from yet
	}
	if s.cur.Load() != nil && !s.dirty && ratings == s.ratings && episode == s.episode && slices.Equal(wanted, s.wanted) {
		return errors.Join(errs...)
	}
	start := time.Now()
	x, err := s.build(ctx, wanted)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("imdb: building the index (the old one stays): %w", err))...)
	}
	s.cur.Store(x)
	s.wanted, s.ratings, s.episode, s.dirty = wanted, ratings, episode, false
	slog.Info("imdb: index built", "titles", len(x.titles), "series", len(x.series), "took", time.Since(start).Round(time.Millisecond))
	return errors.Join(errs...)
}

func (s *Store) stampOf(key string) (stamp, bool) {
	at, ok := s.f.CachedAt(key)
	if !ok {
		return stamp{}, false
	}
	fi, err := os.Stat(s.f.Path(key))
	if err != nil {
		return stamp{}, false
	}
	return stamp{fi.Size(), at.UnixNano()}, true
}

// build reads the episode file (rows whose parent is wanted), then the
// ratings of the wanted ids and of those episodes. wanted is sorted.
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
		key := string(parent) // the buffer is reused, so the map keeps a copy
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
