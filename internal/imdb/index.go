// Package imdb reads IMDb's own daily files (title.ratings and title.episode)
// for the `imdb` score source: it downloads them to disk, builds an index of
// the titles the mapping has, and matches TheTVDB's episodes to IMDb's.
package imdb

import (
	"cmp"
	"slices"
)

// Episode is one episode of an IMDb series. Season and Number are -1 where
// IMDb has `\N`.
type Episode struct {
	ID             string // tconst
	Season, Number int
	Score          float64 // 0 = no rating (no row, or numVotes 0)
}

// numbered: the episode is in IMDb's sequence. A season 0 (specials) or an
// episode 0 (a pilot, a recap) has no place in it that TheTVDB's order can
// be matched against; like a `\N` row, only an exact id reaches it.
func (e Episode) numbered() bool { return e.Season >= 1 && e.Number >= 1 }

// Index is what IMDb's files hold for the wanted titles. It never changes
// once built; the Store swaps in a whole new one.
type Index struct {
	titles map[string]float64   // tconst -> score, for the wanted ids
	series map[string][]Episode // parent tconst -> episodes: numbered ones by (season, number), the others after
}

// NewIndex builds an Index from scores of titles and the episodes of series,
// in any order.
func NewIndex(titles map[string]float64, series map[string][]Episode) *Index {
	x := &Index{titles: titles, series: make(map[string][]Episode, len(series))}
	for id, eps := range series {
		x.series[id] = sortEpisodes(slices.Clone(eps))
	}
	return x
}

// sortEpisodes orders eps as Index keeps them: the numbered ones first,
// each part by (season, number), then id.
func sortEpisodes(eps []Episode) []Episode {
	slices.SortFunc(eps, func(a, b Episode) int {
		if a.numbered() != b.numbered() {
			if a.numbered() {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Number, b.Number), cmp.Compare(a.ID, b.ID))
	})
	return eps
}

// Score is the title's score, 0 for none. Nil-safe.
func (x *Index) Score(id string) float64 {
	if x == nil {
		return 0
	}
	return x.titles[id]
}

// Episodes returns the series' episodes, in the order Match wants them. The
// caller must not change them. Nil-safe.
func (x *Index) Episodes(series string) []Episode {
	if x == nil {
		return nil
	}
	return x.series[series]
}
