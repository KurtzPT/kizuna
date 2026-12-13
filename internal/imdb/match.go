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
	AnchorFile                     // a pair in FixesFile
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
	HowNone How = iota // not set: Match gives every slot one
	HowAnchorTVDB
	HowAnchorPlex
	HowAnchorFile
	HowBetween
	HowSeasonNumber
	HowInOrder
	HowShow     // not Match's: the episode is the show itself (a movie), and carries its score
	NoGapCounts // none: the gap between two anchors has different counts
	NoSeasons   // none: an open stretch whose seasons don't line up
	NoSpecialID // none: a special that no anchor names
	NoRating    // none: IMDb has the episode, without a rating
	NoFile      // none: FixesFile says IMDb doesn't have it
)

var howText = [...]string{
	HowNone:         "",
	HowAnchorTVDB:   "anchor (TheTVDB)",
	HowAnchorPlex:   "anchor (Plex)",
	HowAnchorFile:   "anchor (" + FixesFile + ")",
	HowBetween:      "between anchors",
	HowSeasonNumber: "by season and number",
	HowInOrder:      "in order",
	HowShow:         "the show's score",
	NoGapCounts:     "gap counts differ",
	NoSeasons:       "IMDb's seasons don't line up",
	NoSpecialID:     "special without an IMDb id",
	NoRating:        "IMDb has no rating",
	NoFile:          "set in " + FixesFile,
}

func (h How) String() string {
	if int(h) < len(howText) {
		return howText[h]
	}
	return "?"
}

// Result is one slot's IMDb score (0 = none) and why. At is the season and
// number of the IMDb episode it was matched with; zero when there is none,
// or the episode has no numbers.
type Result struct {
	Score float64
	How   How
	At    Slot
}

// pair is an anchor resolved to positions: slot in the slots, ep in the
// series, and, for one that goes into the sequences, r and i: the position
// among the regular slots and among IMDb's sequence.
type pair struct {
	slot, ep int32
	r, i     int32
	from     AnchorSource
}

// A slot's or an episode's place in its sequence, before it has a position.
const (
	outside int32 = -1 // not in the sequence
	pending int32 = -2 // in the sequence
)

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
// numbers ordered by (season, number), the others after. Anchors first,
// then order between them, then the open stretches. fix, the user's
// corrections (nil for none), adds the anchors that win over all others and
// takes episodes out of either order; an anchor from a special still reaches
// an extra (IMDb's recap is TheTVDB's special). It does no I/O and allocates
// a handful of slices per call.
func Match(slots []Slot, series []Episode, anchors []Anchor, fix *Fix) []Result {
	if fix != nil {
		anchors = withFix(anchors, fix, slots, series)
	}
	res := make([]Result, len(slots))
	// One int32 buffer for everything the matcher indexes: the sequences,
	// where each slot or episode stands in them, and the anchors' scratch.
	buf := make([]int32, 2*len(slots)+2*len(series)+3*len(anchors))
	rs, rpos := buf[:len(slots):len(slots)], buf[len(slots):2*len(slots):2*len(slots)]
	buf = buf[2*len(slots):]
	isq, ipos := buf[:len(series):len(series)], buf[len(series):2*len(series):2*len(series)]
	buf = buf[2*len(series):]
	m := matcher{slots: slots, series: series, res: res}

	// rpos and ipos count the anchors' uses of each slot and episode first.
	pairs := resolve(slots, series, anchors, rpos, ipos)
	// Candidates: regular slots, and numbered episodes, but for those fix
	// leaves out.
	for si, s := range slots {
		rpos[si] = outside
		switch {
		case fix.none(s):
			res[si].How = NoFile
		case s.Season >= 1:
			rpos[si] = pending
		default:
			res[si].How = NoSpecialID
		}
	}
	for ei, e := range series {
		ipos[ei] = outside
		if e.numbered() && !fix.extra(e) {
			ipos[ei] = pending
		}
	}
	// Anchors on a special, or on an episode without numbers, score their
	// slot and stay out of the sequences.
	for _, p := range pairs {
		if p.slot < 0 {
			continue
		}
		if slots[p.slot].Season < 1 || !series[p.ep].numbered() {
			m.set(int(p.slot), int(p.ep), anchorHow(p.from))
			rpos[p.slot], ipos[p.ep] = outside, outside
		}
	}
	nr, ni := int32(0), int32(0)
	for si := range slots {
		if rpos[si] == pending {
			rs[nr], rpos[si] = int32(si), nr
			nr++
		}
	}
	for ei := range series {
		if ipos[ei] == pending {
			isq[ni], ipos[ei] = int32(ei), ni
			ni++
		}
	}
	m.rs, m.isq = rs[:nr], isq[:ni]

	// The anchors of the sequences, by their place among TheTVDB's episodes;
	// those in every longest run that is in the same order on IMDb's side stay.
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
	if fix != nil {
		pairs = dropCrossingFile(pairs)
	}
	kept := inEveryLongestRun(pairs, buf[:n], buf[len(anchors):len(anchors)+n], buf[2*len(anchors):2*len(anchors)+n])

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
	switch from {
	case AnchorPlex:
		return HowAnchorPlex
	case AnchorFile:
		return HowAnchorFile
	}
	return HowAnchorTVDB
}

// withFix returns the anchors Match uses with fix: the file's pairs first,
// then the anchors that share neither a slot nor an IMDb episode with one of
// them. An anchor fix leaves out goes before resolve counts its uses, so it
// can't take a good one down with it as a duplicate. A pair that names no
// slot or no IMDb episode here goes too, rather than displace the anchors on
// its slot and leave nothing.
func withFix(anchors []Anchor, fix *Fix, slots []Slot, series []Episode) []Anchor {
	out := make([]Anchor, 0, len(fix.Pairs)+len(anchors))
	for _, p := range fix.Pairs {
		ei := slices.IndexFunc(series, func(e Episode) bool {
			if p.ID != "" {
				return e.ID == p.ID
			}
			return e.Season == p.At.Season && e.Number == p.At.Number
		})
		if ei >= 0 && slices.Contains(slots, p.Slot) && fix.usable(p.Slot, series[ei]) {
			out = append(out, Anchor{p.Slot, series[ei].ID, AnchorFile})
		}
	}
	file := len(out)
	for _, a := range anchors {
		if slices.ContainsFunc(out[:file], func(u Anchor) bool { return u.Slot == a.Slot || u.ID == a.ID }) {
			continue
		}
		if ei := slices.IndexFunc(series, func(e Episode) bool { return e.ID == a.ID }); ei < 0 || fix.usable(a.Slot, series[ei]) {
			out = append(out, a)
		}
	}
	return out
}

// usable: fix leaves an anchor from slot to e in: slot is no "none", and e
// is no "extra", unless slot is a special.
func (f *Fix) usable(slot Slot, e Episode) bool {
	return !f.none(slot) && (slot.Season < 1 || !f.extra(e))
}

// none: f leaves TheTVDB's episode s out. Nil-safe.
func (f *Fix) none(s Slot) bool { return f != nil && slices.Contains(f.None, s) }

// extra: f leaves IMDb's episode e out. Nil-safe.
func (f *Fix) extra(e Episode) bool {
	return f != nil && slices.Contains(f.Extra, Slot{e.Season, e.Number})
}

// dropCrossingFile drops each pair not from FixesFile that crosses one of
// the file's (pairs sorted by r), so the file's pairs stay in every longest
// run unless they cross each other.
func dropCrossingFile(pairs []pair) []pair {
	var file []pair
	for _, p := range pairs {
		if p.from == AnchorFile {
			file = append(file, p)
		}
	}
	return slices.DeleteFunc(pairs, func(p pair) bool {
		return p.from != AnchorFile && slices.ContainsFunc(file, func(u pair) bool { return (p.r < u.r) != (p.i < u.i) })
	})
}

// resolve turns anchors into pairs of positions. An anchor is dropped (slot
// -1) when its slot isn't among slots, its tconst isn't an episode of the
// series, or another anchor uses the same slot or the same tconst (both go).
// slotUses and epUses are zeroed scratch, one per slot and one per episode.
func resolve(slots []Slot, series []Episode, anchors []Anchor, slotUses, epUses []int32) []pair {
	pairs := make([]pair, len(anchors))
	for k, a := range anchors {
		p := pair{slot: -1, from: a.From}
		si := slices.Index(slots, a.Slot)
		ei := slices.IndexFunc(series, func(e Episode) bool { return e.ID == a.ID })
		if si >= 0 && ei >= 0 {
			p.slot, p.ep = int32(si), int32(ei)
			slotUses[si]++
			epUses[ei]++
		}
		pairs[k] = p
	}
	for k, p := range pairs {
		if p.slot >= 0 && (slotUses[p.slot] > 1 || epUses[p.ep] > 1) {
			pairs[k].slot = -1
		}
	}
	return pairs
}

// inEveryLongestRun returns the pairs (sorted by r) that are in every
// longest run whose i increases, in order. Where two runs differ, neither
// side can be trusted over the other, so their anchors go. ending, starting
// and perLength are scratch as long as pairs; the pairs kept are written over
// the start of pairs.
func inEveryLongestRun(pairs []pair, ending, starting, perLength []int32) []pair {
	// ending[j]: the longest run that ends at j; starting[j]: that starts at j.
	n := runLengths(pairs, ending, perLength, 0, 1)
	runLengths(pairs, starting, perLength, len(pairs)-1, -1)
	clear(perLength)
	for j := range pairs {
		if ending[j]+starting[j]-1 == n {
			perLength[ending[j]-1]++
		}
	}
	kept := 0
	for j := range pairs {
		if ending[j]+starting[j]-1 == n && perLength[ending[j]-1] == 1 {
			pairs[kept] = pairs[j]
			kept++
		}
	}
	return pairs[:kept]
}

// runLengths sets length[j] to the length of the longest run with i
// increasing in the walk's direction (from, step) that ends at j, and
// returns the longest. tails is scratch as long as pairs (patience sorting).
func runLengths(pairs []pair, length, tails []int32, from, step int) int32 {
	n := 0 // tails[k]: the smallest last i of a run of length k+1 so far
	for j := from; j >= 0 && j < len(pairs); j += step {
		i := pairs[j].i * int32(step) // walking backwards, i must decrease
		lo, hi := 0, n
		for lo < hi {
			mid := (lo + hi) / 2
			if tails[mid] < i {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		tails[lo] = i
		if lo == n {
			n++
		}
		length[j] = int32(lo + 1)
	}
	return int32(n)
}

// set gives slot the score of series[ep].
func (m *matcher) set(slot, ep int, how How) {
	e := m.series[ep]
	var at Slot
	if e.numbered() {
		at = Slot{e.Season, e.Number}
	}
	if e.Score > 0 {
		m.res[slot] = Result{e.Score, how, at}
		return
	}
	m.res[slot] = Result{0, NoRating, at}
}

func (m *matcher) fail(rLo, rHi int32, how How) {
	for x := rLo; x < rHi; x++ {
		m.res[m.rs[x]] = Result{How: how}
	}
}

// stretch matches the regular slots rs[rLo:rHi] against IMDb's sequence
// isq[iLo:iHi], the episodes between two anchors (between) or before the
// first or after the last one (open). A failed bySeasonAndNumber leaves
// writes behind; the case after it writes over every slot of the stretch.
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
	case m.bySeasonAndNumber(rLo, rHi, iLo, iHi):
	case m.oneSeasonExtras(rLo, rHi, iLo, iHi):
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

// oneSeasonExtras: IMDb has the stretch as one season, with more episodes
// than TheTVDB, the extras at the end. It holds only where TheTVDB's side
// says something else: the stretch is over several seasons there, or in a
// season numbered differently (when both sides are the same season,
// bySeasonAndNumber has had the last word). And only at the true end: in
// front of an anchor, the extras could be anywhere before it.
func (m *matcher) oneSeasonExtras(rLo, rHi, iLo, iHi int32) bool {
	if iHi-iLo < rHi-rLo || rHi < int32(len(m.rs)) {
		return false
	}
	season := m.series[m.isq[iLo]].Season
	for y := iLo; y < iHi; y++ {
		if m.series[m.isq[y]].Season != season {
			return false
		}
	}
	for x := rLo; x < rHi; x++ {
		if m.slots[m.rs[x]].Season != season {
			return true
		}
	}
	return false
}

// bySeasonAndNumber pairs each slot with the IMDb episode of the same season
// and number, when IMDb has every one of them and its other episodes are
// only extras at the end of a season TheTVDB has (Air Gear: S1 has 25 on
// TheTVDB, 26 on IMDb). It says whether that holds.
func (m *matcher) bySeasonAndNumber(rLo, rHi, iLo, iHi int32) bool {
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
		m.set(int(m.rs[x]), int(m.isq[y]), HowSeasonNumber)
		y++
	}
	if y == iHi {
		return true
	}
	// What is left follows the last slot, in its season, and that season
	// ends there on TheTVDB's side too: before an anchor in the same season,
	// the extras could as well be anywhere in front of it.
	last := m.slots[m.rs[rHi-1]]
	if rHi < int32(len(m.rs)) && m.slots[m.rs[rHi]].Season <= last.Season {
		return false
	}
	for ; y < iHi; y++ {
		if e := m.series[m.isq[y]]; e.Season != last.Season || e.Number <= last.Number {
			return false
		}
	}
	return true
}
