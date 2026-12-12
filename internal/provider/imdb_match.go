package provider

import (
	"cmp"
	"slices"

	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
	"kizuna/internal/sources"
)

// IMDb's episode scores (SCORE_SOURCES' imdb) come from matching TheTVDB's
// episodes with the episodes of an IMDb series, once per build (imdb.Match:
// exact ids first, then order between them). Every episode of the show
// reads the one result, an imdbMatch.

// imdbMatch is the matching of one TheTVDB series' episodes with one IMDb
// series: the slots, TheTVDB's episodes by season and number, and each
// slot's result. Immutable once made.
type imdbMatch struct {
	slots []imdb.Slot   // sorted by (season, number), each once
	res   []imdb.Result // parallel to slots
}

func compareSlots(a, b imdb.Slot) int {
	return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Number, b.Number))
}

// newIMDbMatch matches eps, TheTVDB's episodes, with series, the IMDb
// series' episodes. The anchors are exact ids: TheTVDB's episode records
// (by episode id) first, then Plex's episodes (plex, at their TheTVDB
// spots) for the episodes TheTVDB's records don't name.
func newIMDbMatch(eps []sources.Episode, series []imdb.Episode, records map[int]sources.Crew, plex []sources.Episode) imdbMatch {
	slots := make([]imdb.Slot, len(eps))
	for i, e := range eps {
		slots[i] = imdb.Slot{Season: e.Season, Number: e.Number}
	}
	if !slices.IsSortedFunc(slots, compareSlots) {
		slices.SortFunc(slots, compareSlots)
	}
	slots = slices.CompactFunc(slots, func(a, b imdb.Slot) bool { return a == b })
	var anchors []imdb.Anchor
	for _, e := range eps {
		if id := records[e.ID].IMDb; e.ID > 0 && id != "" {
			anchors = append(anchors, imdb.Anchor{Slot: imdb.Slot{Season: e.Season, Number: e.Number}, ID: id, From: imdb.AnchorTVDB})
		}
	}
	if len(plex) > 0 {
		named := make([]bool, len(slots)) // the slots an anchor has: TheTVDB's wins
		for _, a := range anchors {
			i, _ := slices.BinarySearchFunc(slots, a.Slot, compareSlots)
			named[i] = true
		}
		for _, e := range plex {
			sl := imdb.Slot{Season: e.Season, Number: e.Number}
			if i, ok := slices.BinarySearchFunc(slots, sl, compareSlots); ok && e.IMDb != "" && !named[i] {
				named[i] = true
				anchors = append(anchors, imdb.Anchor{Slot: sl, ID: e.IMDb, From: imdb.AnchorPlex})
			}
		}
	}
	return imdbMatch{slots, imdb.Match(slots, series, anchors)}
}

// of is the result for TheTVDB's episode at a season and number; false for
// an episode that isn't one of the slots.
func (m imdbMatch) of(season, number int) (imdb.Result, bool) {
	i, ok := slices.BinarySearchFunc(m.slots, imdb.Slot{Season: season, Number: number}, compareSlots)
	if !ok {
		return imdb.Result{}, false
	}
	return m.res[i], true
}

// give sets ep's IMDb score, and how it was found, from its TheTVDB
// episode's result.
func (m imdbMatch) give(ep *Ep, season, number int) {
	if r, ok := m.of(season, number); ok {
		ep.scores.note(scoreIMDb, r.Score)
		ep.imdbHow = r.How
	}
}

// imdbIndex is IMDb's current index; nil while SCORE_SOURCES doesn't list
// imdb, or before the first index exists (a new install, the first
// download running). Like the mapping before its first load, IMDb then gives
// nothing and the show is built complete, so a failed download can't make
// every show rebuild every 2 minutes.
func (p *Provider) imdbIndex() *imdb.Index {
	if p.imdb == nil || !p.scoreWanted(scoreIMDb) {
		return nil
	}
	return p.imdb.Index()
}

// imdbEpisodes are the episodes IMDb has for a series' id: none without an
// index or an id.
func (p *Provider) imdbEpisodes(id string) []imdb.Episode {
	return p.imdbIndex().Episodes(id)
}

// imdbSeriesOf is the IMDb series an /anidb entry's episodes are matched
// against, with own: it is the entry's own, an IMDb title of that season
// with episodes, so only the entry's episodes are matched against it.
// Otherwise it is the IMDb series of the TheTVDB series' first entry, and
// every episode of TheTVDB's list is matched against it.
func (p *Provider) imdbSeriesOf(entry mapping.Entry) (series []imdb.Episode, own bool) {
	idx := p.imdbIndex()
	if idx == nil || entry.TVDB.ID == 0 {
		return nil, false
	}
	first := p.lists.ByAID(p.lists.FirstAID(entry.TVDB.ID)).IMDB
	if entry.IMDB != "" && entry.IMDB != first {
		if eps := idx.Episodes(entry.IMDB); len(eps) > 0 {
			return eps, true
		}
	}
	return idx.Episodes(first), false
}

// imdbText is an episode's IMDb score for the match report: its value and
// how it was found, or "none" and why ("" when IMDb wasn't asked: no index,
// no IMDb series).
func (ep *Ep) imdbText() string {
	v := ep.scores.text("imdb")
	switch {
	case v != "" && ep.imdbHow == imdb.HowNone:
		return v + ": the show's score" // a movie's episode is the movie
	case v != "":
		return v + ": " + ep.imdbHow.String()
	case ep.imdbHow != imdb.HowNone:
		return "none: " + ep.imdbHow.String()
	}
	return ""
}
