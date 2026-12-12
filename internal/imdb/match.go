package imdb

import (
	"slices"
)

// Slot is a TheTVDB episode. Season 0 is a special.
type Slot struct{ Season, Number int }

// AnchorSource says where an anchor came from.
type AnchorSource uint8

const (
	AnchorTVDB AnchorSource = iota // TheTVDB's remoteIds
	AnchorPlex                     // Plex's episode Guid
)

// Anchor is an exact link: a TheTVDB episode and its IMDb tconst.
type Anchor struct {
	Slot Slot
	ID   string
	From AnchorSource
}

// How says how an episode's IMDb score was found, or why there is none. Its
// String is the text of the match report.
type How uint8

const (
	HowNone         How = iota // not set: Match gives every slot one
	HowAnchorTVDB              // found
	HowAnchorPlex              // found
	HowBetween                 // found
	HowSeasonNumber            // found
	HowInOrder                 // found
	NoGapCounts                // none: the gap between two anchors has different counts
	NoSeasons                  // none: an open stretch whose seasons don't line up
	NoSpecialID                // none: a special that no anchor names
	NoRating                   // none: IMDb has the episode, without a rating
)

var howText = [...]string{
	HowNone:         "",
	HowAnchorTVDB:   "anchor (TheTVDB)",
	HowAnchorPlex:   "anchor (Plex)",
	HowBetween:      "between anchors",
	HowSeasonNumber: "by season and number",
	HowInOrder:      "in order",
	NoGapCounts:     "gap counts differ",
	NoSeasons:       "IMDb's seasons don't line up",
	NoSpecialID:     "special without an IMDb id",
	NoRating:        "IMDb has no rating",
}

func (h How) String() string {
	if int(h) < len(howText) {
		return howText[h]
	}
	return "?"
}

// Result is one slot's IMDb score (0 = none) and why.
type Result struct {
	Score float64
	How   How
}

// pair is an anchor resolved to positions: slot in the slots, ep in the
// series, and, for one that goes into the sequences, r and i: the position
// among the regular slots and among IMDb's sequence.
type pair struct {
	slot, ep int32
	r, i     int32
	from     AnchorSource
	dup      bool // another anchor uses its slot or its tconst
}

func (e Episode) numbered() bool { return e.Season >= 0 && e.Number >= 0 }

// matcher is Match's state: the two sequences, as indexes into slots and
// series, and the results.
type matcher struct {
	slots  []Slot
	series []Episode
	res    []Result
	rs     []int32 // the regular slots' indexes, in order
	isq    []int32 // IMDb's sequence: indexes into series
}

// Match gives every slot its IMDb score, parallel to slots (aired order,
// specials anywhere). series is the IMDb series' episodes: those with
// numbers ordered by (season, number), the others after. The rules are the
// IMDb spec's: anchors first, then order between them, then the open
// stretches. It does no I/O and allocates a handful of slices per call.
func Match(slots []Slot, series []Episode, anchors []Anchor) []Result {
	res := make([]Result, len(slots))
	// One int32 buffer for everything the matcher indexes: the sequences,
	// where each slot or episode stands in them, and the subsequence's scratch.
	buf := make([]int32, 2*len(slots)+2*len(series)+2*len(anchors))
	rs, rpos := buf[:len(slots):len(slots)], buf[len(slots):2*len(slots):2*len(slots)]
	buf = buf[2*len(slots):]
	isq, ipos := buf[:len(series):len(series)], buf[len(series):2*len(series):2*len(series)]
	buf = buf[2*len(series):]
	tails, prev := buf[:len(anchors):len(anchors)], buf[len(anchors):]
	m := matcher{slots: slots, series: series, res: res}

	// Candidates: regular slots, and numbered episodes.
	for si, s := range slots {
		rpos[si] = -1
		if s.Season >= 1 {
			rpos[si] = -2
		} else {
			res[si].How = NoSpecialID
		}
	}
	for ei, e := range series {
		ipos[ei] = -1
		if e.numbered() {
			ipos[ei] = -2
		}
	}

	pairs := resolve(slots, series, anchors)
	// Anchors on a special, or on an episode without numbers, score their
	// slot and stay out of the sequences.
	for _, p := range pairs {
		if p.slot < 0 {
			continue
		}
		if slots[p.slot].Season < 1 || !series[p.ep].numbered() {
			m.set(int(p.slot), int(p.ep), anchorHow(p.from))
			rpos[p.slot], ipos[p.ep] = -1, -1
		}
	}
	nr, ni := int32(0), int32(0)
	for si := range slots {
		if rpos[si] == -2 {
			rs[nr], rpos[si] = int32(si), nr
			nr++
		}
	}
	for ei := range series {
		if ipos[ei] == -2 {
			isq[ni], ipos[ei] = int32(ei), ni
			ni++
		}
	}
	m.rs, m.isq = rs[:nr], isq[:ni]

	// The anchors of the sequences, by their place among TheTVDB's episodes;
	// the longest run that is in the same order on IMDb's side stays.
	n := 0
	for _, p := range pairs {
		if p.slot >= 0 && rpos[p.slot] >= 0 && ipos[p.ep] >= 0 {
			p.r, p.i = rpos[p.slot], ipos[p.ep]
			pairs[n] = p
			n++
		}
	}
	pairs = pairs[:n]
	slices.SortFunc(pairs, func(a, b pair) int { return int(a.r - b.r) })
	kept := longestRun(pairs, tails, prev)

	prevR, prevI := int32(-1), int32(-1)
	for _, p := range kept {
		m.stretch(prevR+1, p.r, prevI+1, p.i, prevR >= 0)
		m.set(int(m.rs[p.r]), int(m.isq[p.i]), anchorHow(p.from))
		prevR, prevI = p.r, p.i
	}
	m.stretch(prevR+1, nr, prevI+1, ni, false)
	return res
}

func anchorHow(from AnchorSource) How {
	if from == AnchorPlex {
		return HowAnchorPlex
	}
	return HowAnchorTVDB
}

// resolve turns anchors into pairs of positions. An anchor is dropped (slot
// -1) when its slot isn't among slots, its tconst isn't an episode of the
// series, or another anchor uses the same slot or the same tconst (both go).
func resolve(slots []Slot, series []Episode, anchors []Anchor) []pair {
	pairs := make([]pair, len(anchors))
	for k, a := range anchors {
		p := pair{slot: -1, from: a.From}
		si := slices.Index(slots, a.Slot)
		ei := slices.IndexFunc(series, func(e Episode) bool { return e.ID == a.ID })
		if si >= 0 && ei >= 0 {
			p.slot, p.ep = int32(si), int32(ei)
		}
		pairs[k] = p
	}
	for j := range pairs {
		for k := j + 1; k < len(pairs); k++ {
			if pairs[j].slot >= 0 && pairs[k].slot >= 0 && (pairs[j].slot == pairs[k].slot || pairs[j].ep == pairs[k].ep) {
				pairs[j].dup, pairs[k].dup = true, true
			}
		}
	}
	for k := range pairs {
		if pairs[k].dup {
			pairs[k].slot = -1
		}
	}
	return pairs
}

// longestRun returns the longest run of pairs (sorted by r) whose i
// increases, in order. Of several equally long, the one whose last i is
// lowest at each length wins (patience sorting). tails and prev are scratch
// as long as pairs; the run is written over the start of pairs.
func longestRun(pairs []pair, tails, prev []int32) []pair {
	n := 0 // length of the longest run so far; tails[k] ends the best run of length k+1
	for j := range pairs {
		lo, hi := 0, n
		for lo < hi {
			mid := (lo + hi) / 2
			if pairs[tails[mid]].i < pairs[j].i {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		prev[j] = -1
		if lo > 0 {
			prev[j] = tails[lo-1]
		}
		tails[lo] = int32(j)
		if lo == n {
			n++
		}
	}
	if n == 0 {
		return pairs[:0]
	}
	// Walk back from the end of the best run; tails is free by now.
	j := tails[n-1]
	for k := n - 1; k >= 0; k-- {
		tails[k] = j
		j = prev[j]
	}
	for k := 0; k < n; k++ {
		pairs[k] = pairs[tails[k]] // tails[k] >= k: nothing needed is overwritten
	}
	return pairs[:n]
}

// set gives slot the score of series[ep].
func (m *matcher) set(slot, ep int, how How) {
	if sc := m.series[ep].Score; sc > 0 {
		m.res[slot] = Result{sc, how}
		return
	}
	m.res[slot] = Result{0, NoRating}
}

func (m *matcher) fail(rLo, rHi int32, how How) {
	for x := rLo; x < rHi; x++ {
		m.res[m.rs[x]] = Result{0, how}
	}
}

// stretch matches the regular slots rs[rLo:rHi] against IMDb's sequence
// isq[iLo:iHi], the episodes between two anchors (between) or before the
// first or after the last one (open).
func (m *matcher) stretch(rLo, rHi, iLo, iHi int32, between bool) {
	if rLo >= rHi {
		return
	}
	switch {
	case rHi-rLo == iHi-iLo: // the same count: in order
		how := HowInOrder
		if between {
			how = HowBetween
		}
		m.inOrder(rLo, rHi, iLo, how)
	case between:
		m.fail(rLo, rHi, NoGapCounts)
	case m.bySeasonAndNumber(rLo, rHi, iLo, iHi, false):
		m.bySeasonAndNumber(rLo, rHi, iLo, iHi, true)
	case m.oneSeason(iLo, iHi) && iHi-iLo >= rHi-rLo: // IMDb's extras at the end
		m.inOrder(rLo, rHi, iLo, HowInOrder)
	default:
		m.fail(rLo, rHi, NoSeasons)
	}
}

func (m *matcher) inOrder(rLo, rHi, iLo int32, how How) {
	for x := rLo; x < rHi; x++ {
		m.set(int(m.rs[x]), int(m.isq[iLo+x-rLo]), how)
	}
}

// oneSeason: IMDb's stretch is within one season (and not empty).
func (m *matcher) oneSeason(iLo, iHi int32) bool {
	if iLo >= iHi {
		return false
	}
	for y := iLo; y < iHi; y++ {
		if m.series[m.isq[y]].Season != m.series[m.isq[iLo]].Season {
			return false
		}
	}
	return true
}

// bySeasonAndNumber pairs each slot with the IMDb episode of the same season
// and number, when IMDb has every one of them and its other episodes are
// only extras at the end of a season TheTVDB has (Air Gear: S1 has 25 on
// TheTVDB, 26 on IMDb). With write false it only says whether that holds.
func (m *matcher) bySeasonAndNumber(rLo, rHi, iLo, iHi int32, write bool) bool {
	y := iLo
	for x := rLo; x < rHi; x++ {
		s := m.slots[m.rs[x]]
		for ; y < iHi; y++ {
			e := m.series[m.isq[y]]
			if e.Season == s.Season && e.Number == s.Number {
				break
			}
			// Skipped: only an extra after the last episode of the season
			// the slot before this one is in.
			if x == rLo {
				return false
			}
			before := m.slots[m.rs[x-1]]
			if e.Season != before.Season || e.Number <= before.Number || s.Season == before.Season {
				return false
			}
		}
		if y == iHi {
			return false
		}
		if write {
			m.set(int(m.rs[x]), int(m.isq[y]), HowSeasonNumber)
		}
		y++
	}
	last := m.slots[m.rs[rHi-1]]
	for ; y < iHi; y++ { // what is left follows the last slot, in its season
		if e := m.series[m.isq[y]]; e.Season != last.Season || e.Number <= last.Number {
			return false
		}
	}
	return true
}
