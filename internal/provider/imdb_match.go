package provider

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
	"kizuna/internal/sources"
)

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

func compareAnchors(a, b imdb.Anchor) int {
	return cmp.Or(compareSlots(a.Slot, b.Slot), strings.Compare(a.ID, b.ID))
}

func slotOf(e sources.Episode) imdb.Slot { return imdb.Slot{Season: e.Season, Number: e.Number} }

// newIMDbMatch matches eps, TheTVDB's episodes in any order, with series,
// the IMDb series' episodes. An episode may be in eps twice (two AniDB
// episodes on it): it is one slot and one anchor. The regular episodes
// after the last one aired by today (an air date "YYYY-MM-DD" not after
// it) are left out: IMDb doesn't list them yet, and counted they would
// break the count rules. They get no result. The anchors are exact ids:
// TheTVDB's records of eps, then Plex's episodes (plex, at their TheTVDB
// spots) for the slots the records don't name. fix is the user's corrections
// for the IMDb series (imdb.FixesFile), nil for none. Records still on their
// way, or failed, are recorded in m: the show is built again soon, as for
// crew.
func newIMDbMatch(eps []sources.Episode, series []imdb.Episode, fix *imdb.Fix, records *lazy[episodeRecords], plex []sources.Episode, m *misses, today time.Time) imdbMatch {
	var buf [len(time.DateOnly)]byte
	day := today.AppendFormat(buf[:0], time.DateOnly)
	var last imdb.Slot // the last regular episode aired; zero: none
	for _, e := range eps {
		if sl := slotOf(e); sl.Season >= 1 && e.Aired != "" && e.Aired <= string(day) && compareSlots(sl, last) > 0 {
			last = sl
		}
	}
	slots := make([]imdb.Slot, 0, len(eps))
	for _, e := range eps {
		if sl := slotOf(e); sl.Season < 1 || compareSlots(sl, last) <= 0 {
			slots = append(slots, sl)
		}
	}
	if !slices.IsSortedFunc(slots, compareSlots) {
		slices.SortFunc(slots, compareSlots)
	}
	slots = slices.Compact(slots)
	r := records.get(m)
	if r.pending {
		m.add(missCrewRecords)
	}
	var anchors []imdb.Anchor
	for _, e := range eps {
		if id := r.byID[e.ID].IMDb; e.ID > 0 && id != "" {
			anchors = append(anchors, imdb.Anchor{Slot: slotOf(e), ID: id, From: imdb.AnchorTVDB})
		}
	}
	slices.SortFunc(anchors, compareAnchors)
	anchors = slices.Compact(anchors)
	named := len(anchors)
	for _, e := range plex {
		_, taken := slices.BinarySearchFunc(anchors[:named], slotOf(e), func(a imdb.Anchor, sl imdb.Slot) int { return compareSlots(a.Slot, sl) })
		if e.IMDb != "" && !taken {
			anchors = append(anchors, imdb.Anchor{Slot: slotOf(e), ID: e.IMDb, From: imdb.AnchorPlex})
		}
	}
	return imdbMatch{slots, imdb.Match(slots, series, anchors, fix)}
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
		ep.imdbHow, ep.imdbAt = r.How, r.At
	}
}

// imdbIndex is IMDb's current index; nil while SCORE_SOURCES doesn't list
// imdb, or before the first index exists (a new install, the first
// download running). Like the mapping before its first load, IMDb then gives
// nothing and the show is built complete, so a failed download can't make
// every show rebuild every 2 minutes. A build reads it once: its show score
// and its episodes' come from one index.
func (p *Provider) imdbIndex() *imdb.Index {
	if !p.scoreWanted(scoreIMDb) {
		return nil
	}
	return p.imdb.Index()
}

// imdbTitles are an entry's IMDb titles: series, the IMDb series of its
// TheTVDB series (the series' first entry's id), and own, the entry's id
// when it is another title (IMDb lists that season apart). An entry on no
// TheTVDB series has only own. "" for none.
func (p *Provider) imdbTitles(entry mapping.Entry) (series, own string) {
	if entry.TVDB.ID == 0 {
		return "", entry.IMDB
	}
	series = p.lists.ByAID(p.lists.FirstAID(entry.TVDB.ID)).IMDB
	if entry.IMDB != series {
		own = entry.IMDB
	}
	return series, own
}

// imdbSeriesOf is the IMDb series an /anidb entry's episodes are matched
// against, in x, and the user's corrections for it. With own, it is the
// entry's own title, which has episodes: only the entry's episodes are
// matched against it. Otherwise it is the TheTVDB series' IMDb series, and
// all of TheTVDB's list is. None for an entry on no TheTVDB series.
func (p *Provider) imdbSeriesOf(x *imdb.Index, entry mapping.Entry) (eps []imdb.Episode, fix *imdb.Fix, own bool) {
	if entry.TVDB.ID == 0 {
		return nil, nil, false
	}
	series, ownID := p.imdbTitles(entry)
	if eps := x.Episodes(ownID); len(eps) > 0 {
		return eps, p.imdb.Fix(ownID), true
	}
	return x.Episodes(series), p.imdb.Fix(series), false
}

// imdbText is an episode's IMDb score for the match report: its value and
// how it was found, or "none" and why ("" when IMDb wasn't asked: no index,
// no IMDb series).
func (ep *Ep) imdbText() string {
	v := ep.scores.text("imdb")
	if v == "" {
		if ep.imdbHow == imdb.HowNone {
			return ""
		}
		v = "none"
	}
	v += ": " + ep.imdbHow.String()
	if at := ep.imdbAt; at != (imdb.Slot{}) {
		v += fmt.Sprintf(" (IMDb S%dE%d)", at.Season, at.Number)
	}
	return v
}

// walkRecords: how many records past an /anidb entry's episodes edgeAnchors
// fetches on each side.
const walkRecords = 5

// edgeAnchors adds to records, for an /anidb entry matched with its series'
// IMDb episodes, TheTVDB's records of the regular episodes next to the
// entry's (ids), going away from it on each side until one names an IMDb
// episode, at most walkRecords a side. Without that anchor, the stretch from
// the entry's first anchor back to the series' start (or from its last one
// to the end) must line up as a whole, and one recap anywhere in it costs
// the entry's edge episodes their scores. A side whose edge episode names
// one itself takes none. Only aired episodes are walked: IMDb doesn't list
// the others yet. pending: a record is still on its way, and the build is
// made again soon, as for crew.
func (p *Provider) edgeAnchors(ctx context.Context, eps []sources.Episode, ids []int, records map[int]sources.EpisodeRecord, ph sources.Phase, today time.Time) (pending bool) {
	var buf [len(time.DateOnly)]byte
	day := string(today.AppendFormat(buf[:0], time.DateOnly))
	order := make([]sources.Episode, 0, len(eps))
	for _, e := range eps {
		if e.Season >= 1 && e.Aired != "" && e.Aired <= day {
			order = append(order, e)
		}
	}
	slices.SortFunc(order, func(a, b sources.Episode) int { return compareSlots(slotOf(a), slotOf(b)) })
	first, last := -1, -1
	for i, e := range order {
		if slices.Contains(ids, e.ID) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return false
	}
	for _, side := range [...]struct{ edge, step int }{{first, -1}, {last, 1}} {
		if records[order[side.edge].ID].IMDb != "" {
			continue
		}
		for k := 1; k <= walkRecords; k++ {
			i := side.edge + k*side.step
			if i < 0 || i >= len(order) {
				break
			}
			id := order[i].ID
			got, wait := p.tvdb.EpisodeRecords(ctx, []int{id}, ph)
			r, ok := got[id]
			if ok {
				records[id] = r
			}
			if wait {
				pending = true
				break
			}
			if r.IMDb != "" {
				break
			}
		}
	}
	return pending
}
