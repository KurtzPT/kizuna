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
	malByMapping  malPick = "mapping"
	malOnlyLink   malPick = "AniDB's only link"
	malNoFit      malPick = "first link that answered (no type fit)"
	malFailed     malPick = "AniDB's first link (MAL failed)"
	malFailedNone malPick = "none (MAL failed)"
	malNoClient   malPick = "AniDB's first link (no MAL client id)"
	malAllGone    malPick = "none (every link 404)"
)

const malEntryStep = "MyAnimeList entry"

func malTypeMatch(n int) malPick { return malPick("type match among " + strconv.Itoa(n)) }

func malNote(id int, how malPick) string { return strconv.Itoa(id) + ": " + string(how) }

type malCandidate struct {
	id    int
	anime sources.MALAnime
}

// AniDB's MAL links list every MyAnimeList entry tied to the AniDB entry
// (specials, recaps, parts) in no useful order.
func (ss *showSources) setMAL(ctx context.Context, a *sources.AniDBAnime, mapped int) {
	p := ss.p
	var links []int
	if a != nil {
		links = a.MALIDs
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
	case !p.mal.Enabled():
		id, how = links[0], malNoClient
	default:
		ss.mal.from(missMAL, links[0], true, func() (sources.MALAnime, error) { return ss.lookupMAL(ctx, a) })
		return
	}
	if ss.rec != nil {
		ss.rec.Step(malEntryStep)(malNote(id, how))
	}
	ss.mal.from(missMAL, id, p.mal.Enabled(), func() (sources.MALAnime, error) { return p.mal.Anime(ctx, id, ss.phase) })
}

func (ss *showSources) lookupMAL(ctx context.Context, a *sources.AniDBAnime) (sources.MALAnime, error) {
	done := ss.rec.Step(malEntryStep)
	links := a.MALIDs
	cands := make([]malCandidate, 0, len(links))
	for _, id := range links {
		c, err := ss.p.mal.Anime(ctx, id, ss.phase)
		if fetch.IsNotFound(err) {
			continue
		}
		if err != nil {
			if len(cands) > 0 && cands[0].id == links[0] {
				if ss.rec != nil {
					done(malNote(links[0], malFailed))
				}
				return cands[0].anime, err
			}
			if ss.rec != nil {
				done(string(malFailedNone))
			}
			return sources.MALAnime{}, err
		}
		cands = append(cands, malCandidate{id, c})
	}
	if len(cands) == 0 {
		if ss.rec != nil {
			done(string(malAllGone))
		}
		return sources.MALAnime{}, nil
	}
	i, fit := pickMALLink(a, cands)
	if !fit {
		if ss.rec != nil {
			done(malNote(cands[0].id, malNoFit))
		}
		return cands[0].anime, nil
	}
	if ss.rec != nil {
		done(malNote(cands[i].id, malTypeMatch(len(cands))))
	}
	return cands[i].anime, nil
}

func pickMALLink(a *sources.AniDBAnime, cands []malCandidate) (int, bool) {
	best, bestGap, bestDate := -1, 0, false
	for i, c := range cands {
		if !a.FitsMALType(c.anime.MediaType) {
			continue
		}
		gap := episodeGap(c.anime.Episodes, a.EpisodeCount)
		date := a.StartDate != "" && c.anime.Details.Date == a.StartDate
		if best < 0 || gap < bestGap || gap == bestGap && date && !bestDate {
			best, bestGap, bestDate = i, gap, date
		}
	}
	return best, best >= 0
}

func episodeGap(mal, anidb int) int {
	if mal <= 0 || anidb <= 0 {
		return math.MaxInt
	}
	return max(mal-anidb, anidb-mal)
}
