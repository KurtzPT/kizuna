package provider

import (
	"context"
	"math"
	"strconv"

	"kizuna/internal/fetch"
	"kizuna/internal/sources"
)

type malPick string

const (
	malByMapping malPick = "mapping"
	malOnlyLink  malPick = "AniDB's only link"
	malNoFit     malPick = "AniDB's first link (no type fit)"
	malFailed    malPick = "AniDB's first link (MAL failed)"
	malNoClient  malPick = "AniDB's first link (no MAL client id)"
	malAllGone   malPick = "none (every link 404)"
)

const malEntryStep = "MyAnimeList entry"

func malTypeMatch(n int) malPick { return malPick("type match among " + strconv.Itoa(n)) }

func malNote(id int, how malPick) string { return strconv.Itoa(id) + ": " + string(how) }

// AniDB's MAL links list every MyAnimeList entry tied to the AniDB entry
// (specials, recaps, parts) in no useful order.
func (ss *showSources) setMAL(ctx context.Context, a *sources.AniDBAnime, mapped int) {
	p := ss.p
	var links []int
	if a != nil {
		links = a.MALIDs
	}
	if mapped == 0 && len(links) > 1 && p.mal.Enabled() {
		fallback := links[0]
		ss.mal.from(missMAL, fallback, true, func() (sources.MALAnime, error) { return ss.lookupMAL(ctx, a) })
		return
	}
	var id int
	var how malPick
	switch {
	case mapped != 0:
		id, how = mapped, malByMapping
	case len(links) == 0:
		return
	case len(links) == 1:
		id, how = links[0], malOnlyLink
	default:
		id, how = links[0], malNoClient
	}
	if ss.rec != nil {
		ss.rec.Step(malEntryStep)(malNote(id, how))
	}
	ss.mal.from(missMAL, id, p.mal.Enabled(), func() (sources.MALAnime, error) { return p.mal.Anime(ctx, id, ss.phase) })
}

func (ss *showSources) lookupMAL(ctx context.Context, a *sources.AniDBAnime) (sources.MALAnime, error) {
	done := ss.rec.Step(malEntryStep)
	links := a.MALIDs
	ids := make([]int, 0, len(links))
	cands := make([]sources.MALAnime, 0, len(links))
	var onFailure sources.MALAnime
	for i, id := range links {
		c, err := ss.p.mal.Anime(ctx, id, ss.phase)
		if fetch.IsNotFound(err) {
			continue
		}
		if err != nil {
			if ss.rec != nil {
				done(malNote(links[0], malFailed))
			}
			return onFailure, err
		}
		if i == 0 {
			onFailure = c
		}
		ids, cands = append(ids, id), append(cands, c)
	}
	if len(cands) == 0 {
		done(string(malAllGone))
		return sources.MALAnime{}, nil
	}
	const firstAnswered = 0
	i, fit := pickMALLink(a, cands)
	if !fit {
		i = firstAnswered
	}
	if ss.rec != nil {
		how := malNoFit
		if fit {
			how = malTypeMatch(len(cands))
		}
		done(malNote(ids[i], how))
	}
	return cands[i], nil
}

func pickMALLink(a *sources.AniDBAnime, cands []sources.MALAnime) (int, bool) {
	best, bestGap, bestDate := -1, 0, false
	for i, c := range cands {
		if !a.FitsMALType(c.MediaType) {
			continue
		}
		gap := episodeGap(c.Episodes, a.EpisodeCount)
		date := a.StartDate != "" && c.Details.Date == a.StartDate
		if best < 0 || gap < bestGap || gap == bestGap && date && !bestDate {
			best, bestGap, bestDate = i, gap, date
		}
	}
	return best, best >= 0
}

func episodeGap(a, b int) int {
	if a <= 0 || b <= 0 {
		return math.MaxInt
	}
	return max(a-b, b-a)
}
