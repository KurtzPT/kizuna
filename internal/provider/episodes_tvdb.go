package provider

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
	"kizuna/internal/report"
	"kizuna/internal/sources"
)

// tvdbPairing is what a /tvdb show's AniDB entries tell about each place on
// its episode list (TheTVDB's): AniDB's titles, and the place of the same
// AniDB episode on the other site, TheMovieDb, which often splits seasons
// differently (One Piece: TVDB S2E1 is AniDB episode 9, TMDB S2E1 is
// episode 62).
type tvdbPairing struct {
	titles  map[tvdbSpot]anidbTitles
	other   map[tvdbSpot]otherPlace
	loading []int // AniDB entries not cached yet, fetched in the background
}

// otherPlace is an episode's place on TheMovieDb. on is false when the
// mapping puts its AniDB entry on another show there, or a TMDB exception
// says the episode has no counterpart: it pairs with nothing.
type otherPlace struct {
	at tmdbSpot
	on bool
}

type anidbTitles struct {
	title, any string
	aid        int    // the AniDB entry and episode it is, for the match report
	epNo       string // (formatted only when recording: see tvdbEpisodeTitles)
}

// atListed looks up an episode by its place on the list, else (regular
// episodes) by its absolute number, for entries mapped in absolute order.
func atListed[V any](m map[tvdbSpot]V, ep *Ep) (V, bool) {
	v, ok := m[ep.listed]
	if !ok && ep.Season > 0 {
		v, ok = m[tvdbSpot{season: -1, number: ep.Index}]
	}
	return v, ok
}

// otherAt: an episode's place on TheMovieDb, through AniDB. An episode
// whose AniDB entry is on another show there has none, nor has one a TMDB
// exception says has no counterpart. Without an AniDB counterpart (not
// cached yet, or a TheTVDB-only extra), or one the mapping doesn't place on
// TheMovieDb (no TMDB season or exception), a regular episode
// goes by its absolute number, which doesn't depend on how either site
// splits seasons (an absolute number the other site doesn't have pairs with
// nothing). A special has no absolute number: it keeps its number in season
// 0, as unlisted specials do everywhere else.
func (pr tvdbPairing) otherAt(ep *Ep) (tmdbSpot, bool) {
	if o, ok := atListed(pr.other, ep); ok {
		return o.at, o.on
	}
	if ep.Season > 0 {
		// Absolute order: the one place TheTVDB's number is TheMovieDb's key.
		return tmdbSpot{season: -1, number: ep.Index}, true
	}
	return tmdbSpotAtSameNumbers(ep.listed), true
}

// tvdbBuild is what the steps of a /tvdb build share.
type tvdbBuild struct {
	tvdbID, tmdbID int                 // tmdbID 0 = no TheMovieDb show
	aid            int                 // the series' first AniDB entry (0 = none), looked up once per build
	first          *sources.AniDBAnime // its details (nil = not available)
	eps            []sources.Episode   // TheTVDB's episode list, absolute numbers filled in
	// tmdbEps: TheMovieDb's episode list, for the titles, the crew and the
	// season posters; fetched from the build's start (startTMDB; empty when
	// the show isn't there, or no setting asks the list for anything:
	// tmdbOn, with tmdbListed).
	tmdbEps    lazy[episodeIndex[tmdbSite]]
	tmdbListed bool
	// crew: TheTVDB's crew records of every episode, fetched from start when
	// tvdb is first in EPISODE_CREW_SOURCES, or when IMDb's episodes are
	// matched (imdbEps): the records name the episodes' IMDb ids. No f
	// otherwise: they are asked at crew time, for the episodes with a gap
	// (tvdbCrew).
	crew lazy[episodeRecords]
	// imdbEps: the episodes IMDb has for the series' IMDb id, to match
	// TheTVDB's with (tvdbIMDbScores); none without an index, an id or
	// episodes, and then IMDb gives the episodes nothing.
	imdbEps []imdb.Episode
	imdbFix *imdb.Fix // the user's corrections for it (imdb.FixesFile)
	// partial: TheTVDB's list came back with parts missing.
	partial bool
	// plex: Plex's episode list, at each episode's own TheTVDB spot, read
	// for the titles (tvdbPlexTitles) or the crew (episodeCrew); fetched from
	// start when read for crew.
	plex plexEpisodes
	// started: what startTMDB and start fetch ahead. The build waits for it
	// before it returns.
	started group
	// photos: the crew photos of the build's sources (episode_crew.go).
	photos crewPhotos
	// miss: what the episodes read that did not come. Written by enrichTVDB's
	// goroutine, then by the build once it has joined it.
	miss misses
}

// newTVDBBuild starts a build of TheTVDB series tvdbID, whose first AniDB
// entry is aid. The rest is set as the build learns it.
func newTVDBBuild(tvdbID, aid int) *tvdbBuild {
	return &tvdbBuild{tvdbID: tvdbID, aid: aid}
}

// tmdbOn reports whether TheMovieDb's episode list is fetched: only for a
// show found there, and when a setting asks it for something
// (tmdbEpisodesListed: tmdbListed).
func (b *tvdbBuild) tmdbOn() bool {
	return b.tmdbID > 0 && b.tmdbListed
}

// episodeRecords is TheTVDB.EpisodeRecords' answer: the records by TheTVDB
// episode, and pending: some are still on their way, or their request
// failed.
type episodeRecords struct {
	byID    map[int]sources.EpisodeRecord
	pending bool
}

// startTMDB looks up TheMovieDb's show (tmdbShow: tmdbShowOf's) and
// fetches its episode list into b.tmdbEps, as soon as the build starts: it
// needs only the show's id, not TheTVDB's list, and both can take a while
// on a long show. The list takes the cached TheTVDB list's phase
// (CachedPhase), as the build's isn't known yet: read here, before
// TheTVDB's list downloads, so no page is read half-written.
func (b *tvdbBuild) startTMDB(ctx context.Context, p *Provider, tmdbShow func() (int, error)) {
	b.tmdbListed = p.tmdbEpisodesListed(true)
	var ph sources.Phase
	if b.tmdbListed { // the pages are read only for a list that will be fetched
		ph = p.tvdb.CachedPhase(b.tvdbID)
	}
	b.tmdbEps.from(missTMDBEpisodes, 1, b.tmdbListed, func() (episodeIndex[tmdbSite], error) {
		if id, _ := tmdbShow(); id > 0 { // tmdbOn, once the build has set tmdbID from the same lookup
			return p.tmdbEpisodeIndex(ctx, id, ph)
		}
		return episodeIndex[tmdbSite]{}, nil
	})
	b.tmdbEps.start(&b.started)
}

// start starts what the build needs whatever AniDB answers, once TheTVDB's
// list is in: Plex's list, when it is read for episode crew (plexCrewRead),
// and TheTVDB's crew records for every episode, when tvdb is first in
// EPISODE_CREW_SOURCES or IMDb's episodes are matched (their IMDb ids are
// the anchors). Otherwise the records are asked at crew time, only for the
// episodes the sources before tvdb left a gap in (tvdbCrew). ph: the build's
// phase, which sets how long the records are kept.
func (b *tvdbBuild) start(ctx context.Context, p *Provider, ph sources.Phase) {
	if p.plexEpisodesListed(b.tvdbID, false) { // the closure only when used: it allocates
		b.plex.at = func(ep *Ep) (tvdbSpot, bool) { return ep.listed, true } // each at its own TheTVDB spot
		b.plex.x.from(missPlexEpisodes, b.tvdbID, true, func() (episodeIndex[tvdbSite], error) {
			return p.plexEpisodeIndex(ctx, b.tvdbID, ph)
		})
		if b.plex.crew = p.plexCrewRead(b.tvdbID); b.plex.crew {
			b.plex.x.start(&b.started)
		}
	}
	if order := p.cfg.EpisodeCrewSources; len(b.imdbEps) == 0 && (len(order) == 0 || order[0] != "tvdb") {
		return
	}
	ids := make([]int, 0, len(b.eps))
	for _, e := range b.eps {
		if e.ID > 0 {
			ids = append(ids, e.ID)
		}
	}
	b.crew.from(missCrewRecords, 1, true, func() (episodeRecords, error) {
		records, pending := p.tvdb.EpisodeRecords(ctx, ids, ph)
		return episodeRecords{records, pending}, nil
	})
	b.crew.start(&b.started)
}

// onTMDBShow reports whether an entry has a place on the show on TheMovieDb.
// Every entry walked is on the TVDB series; an entry of another TMDB show
// has no place on this one.
func (b *tvdbBuild) onTMDBShow(e mapping.Entry) bool {
	return e.TMDB.ID == 0 || e.TMDB.ID == b.tmdbID
}

// tvdbPairing walks every AniDB entry of a /tvdb series. b.first (b.aid's)
// is already fetched: the first entry isn't looked up again, so a mapping
// reload during the build can't pair with another entry's details. Other entries come from the cache; missing ones are fetched in the
// background for the next build, and ready is false meanwhile (not for an
// entry in its 24 h block after an AniDB error: no build before then gets
// it). record notes those missing entries in pr.loading, for the match report.
func (p *Provider) tvdbPairing(b *tvdbBuild, record bool) (pr tvdbPairing, ready bool) {
	pr = tvdbPairing{titles: map[tvdbSpot]anidbTitles{}, other: map[tvdbSpot]otherPlace{}}
	ready = true
	for _, aid := range p.lists.AIDsForTVDB(b.tvdbID) {
		a := b.first
		if aid != b.aid {
			var fresh bool
			if a, fresh = p.anidb.Peek(aid); !fresh && p.anidb.Enabled() {
				p.anidb.Prefetch(aid)
				if _, blocked := p.anidb.BlockedUntil(aid); a == nil && !blocked {
					ready = false
					if record {
						pr.loading = append(pr.loading, aid)
					}
				}
			}
		}
		if a == nil {
			continue
		}
		e := p.lists.ByAID(aid)
		es, otherOK := p.spotsOf(e), b.onTMDBShow(e)
		for _, ae := range a.Episodes {
			sp, ok := es.tvdbAt(ae.Season, ae.ListIndex())
			if !ok {
				continue
			}
			if _, taken := pr.titles[sp]; !taken { // first entry wins
				title, anyTitle := p.anidbEpisodeTitle(ae.Titles)
				pr.titles[sp] = anidbTitles{title, anyTitle, aid, ae.EpNo}
			}
			if _, taken := pr.other[sp]; taken {
				continue
			}
			if !otherOK { // on another show there: no pairing, not the absolute-number fallback
				pr.other[sp] = otherPlace{}
				continue
			}
			if !es.tmdbPlaces(ae.Season, ae.ListIndex()) {
				// No TMDB season or exception (a TMDB id only Fribb has): TheTVDB's
				// spot says nothing about TheMovieDb's split, so otherAt pairs it
				// by absolute number, as before the entry was cached.
				continue
			}
			if o, ok := es.tmdbAt(ae.Season, ae.ListIndex()); ok {
				pr.other[sp] = otherPlace{o, true}
			} else if es.tmdb.HasException(ae.Season, ae.ListIndex()) { // the mapping says it has none there
				pr.other[sp] = otherPlace{}
			}
		}
	}
	return pr, ready
}

// tvdbEpisodeTitles adds every title EPISODE_TITLES may pick to a /tvdb show:
// TheMovieDb's (TheTVDB's, from the episode list, is already set), paired
// through AniDB (tvdbPairing), and AniDB's, through every AniDB entry of the
// series. TheMovieDb's list is b.tmdbEps. Returns the pairing for the crew
// (episodeCrew). Some AniDB entries still missing are recorded in b.miss.
func (p *Provider) tvdbEpisodeTitles(ctx context.Context, s *Show, b *tvdbBuild) tvdbPairing {
	order := p.cfg.EpisodeTitles
	tmdbOn := b.tmdbOn()
	rec := report.RecorderFrom(ctx)
	var pr tvdbPairing
	if tmdbOn || slices.Contains(order, "anidb") { // TheMovieDb's list needs the pairing: its crew, its season posters
		var ready bool
		if pr, ready = p.tvdbPairing(b, rec != nil); !ready {
			b.miss.add(missLaterEntries)
		}
		if len(pr.loading) > 0 { // only when recording
			ids := make([]string, len(pr.loading))
			for i, aid := range pr.loading {
				ids[i] = strconv.Itoa(aid)
			}
			rec.Check(report.Check{Level: report.LevelWarn, Cause: true,
				Title: plural(len(pr.loading), "AniDB entry was", "AniDB entries were") + " still loading",
				Text: "AniDB " + joinShort(ids, 8) + " were not cached yet and are being fetched in the background (AniDB allows few requests), " +
					"so their episodes got titles from other sources for now. The next build uses them.", Section: report.SectionEpisodes})
		}
	}
	if titled, sc := slices.Contains(order, "tmdb"), p.scoreFor(scoreTMDB); tmdbOn && (titled || sc != noScore) {
		tm := pairedList[tmdbSite]{b.tmdbEps.get(&b.miss), pr.otherAt}
		s.eachEpisode(func(ep *Ep) { tm.give(ep, "tmdb", titled, sc, rec != nil) })
	}
	if slices.Contains(order, "anidb") {
		s.eachEpisode(func(ep *Ep) {
			if f, ok := atListed(pr.titles, ep); ok {
				ep.setTitle("anidb", f.title)
				ep.anyTitle = f.any
				if rec != nil {
					ep.setPair("anidb", fmt.Sprintf("%d ep %s", f.aid, f.epNo))
				}
			}
		})
	}
	return pr
}

// tvdbIMDbScores gives a /tvdb show's episodes their IMDb scores. TheTVDB's
// list is matched with the IMDb series' episodes (b.imdbEps); each episode
// takes its own spot's result. The anchors are TheTVDB's records (b.crew)
// and the episodes of Plex's list (plex), when it was read.
func tvdbIMDbScores(s *Show, b *tvdbBuild, plex pairedList[tvdbSite], today time.Time) {
	if len(b.imdbEps) == 0 {
		return
	}
	m := newIMDbMatch(b.eps, b.imdbEps, b.imdbFix, &b.crew, plex.x.eps, &b.miss, today)
	s.eachEpisode(func(ep *Ep) { m.give(ep, ep.listed.season, ep.listed.number) })
}

// tvdbPlexTitles adds Plex's episode titles to a /tvdb show, when its list
// can add something (plexListNeeded: in /tvdb only a title counts; the
// episodes' other values come only from TheTVDB). It reuses the list start
// read for crew. Plex's episodes are in TheTVDB's aired order: each lands at
// its own TheTVDB spot (Ep.listed), not TheMovieDb's. They set no TheTVDB
// episode (Ep.tvdbEp). The list failing or coming back partial is recorded
// in b.miss.
func (p *Provider) tvdbPlexTitles(ctx context.Context, s *Show, b *tvdbBuild) {
	if !b.plex.x.fetches() || !p.plexListNeeded(s, !b.partial, false, b.plex.on) {
		return
	}
	b.plex.read(&b.miss)
	record := report.RecorderFrom(ctx) != nil
	s.eachEpisode(func(ep *Ep) { b.plex.list.give(ep, "plex", true, noScore, record) })
}
