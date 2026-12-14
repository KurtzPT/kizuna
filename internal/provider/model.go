package provider

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"kizuna/internal/anidb"
	"kizuna/internal/fetch"
	"kizuna/internal/imdb"
	"kizuna/internal/mapping"
	"kizuna/internal/sources"
)

// The build errors for a show that doesn't exist (buildShow sorts by them).
var (
	errUnknownAID = errors.New("unknown") // neither the title list nor AniDB knows the aid
	errNoEpisodes = errors.New("TheTVDB has no episodes for this show")
)

// Show is the source-independent model of one Plex show. Both modes build
// it; plex JSON is produced from it in items.go.
type Show struct {
	Root          string // rating key of the show: "anidb-123" or "tvdb-456"
	Title         string
	OriginalTitle string
	Summary       string
	Date          string // YYYY-MM-DD
	Studio        string
	ContentRating string
	Minutes       int
	Genres        []string
	Directors     []string
	Writers       []string
	Roles         []sources.Person // actor + character
	Guids         []string         // tvdb://1, tmdb://2, imdb://tt3
	Art           sources.Art
	// scores: the show's audience scores (SCORE_SOURCES, scores.go).
	scores scores
	// SeasonArt: each Plex season's art (art.go), by season number.
	SeasonArt map[int]sources.Art
	Episodes  map[int][]Ep // season -> episodes sorted by index
	// Complete: false when something was missing (AniDB details, a failed or
	// partial TVDB/TMDB episode list, a failed show-level source, the build's
	// time running out): the model is cached briefly and rebuilt. Without
	// ANIDB_CLIENT, AniDB details are nothing to wait for. Set only by
	// buildShow, from the build's ledger (misses).
	Complete bool
	// Placeholders: the episode list is unknown (an /anidb show built without
	// AniDB details), so any S01/S00 episode Plex asks for is a bare
	// "Episode N" and the files still match. The next refresh with AniDB
	// details replaces them.
	Placeholders bool
	// anidbBlocked: an /anidb show built without AniDB details because the
	// anime is in its 24 h block after an AniDB error (zero = not): complete
	// all the same, as no build before then can get them.
	anidbBlocked time.Time
	// phase: the build's, which sets how long the records it asks for are
	// kept: the AniDB entry's in /anidb, TheTVDB's episode list's in /tvdb
	// (set once the list is in: what starts before then can't read it).
	phase sources.Phase
	// episodeGuids: each episode paired with a TheTVDB episode carries its
	// tvdb:// GUID (a special-only show, whose show has none of TheTVDB's).
	episodeGuids bool

	build string // match report build that made it (report.Recorder.ID)

	// images, seasonImages: the show's and each season's Plex image list;
	// ratings, audience: the show's score entries and the one that is its
	// audienceRating (made from scores); path, seasons: the show's and each
	// season's names in an item. All made once by setShared when the build
	// is done (items.go), and only read after: every request shares them.
	images       []Image
	ratings      []Rating
	audience     Rating
	seasonImages map[int][]Image
	path         string
	seasons      map[int]seasonRef

	// artBy: which sources gave the art, for the match report (nil with the
	// reports off).
	artBy *artSources

	// crew: each name on the episodes' crew, its key for the photo memory
	// and the source of the photo the build found (finishCrew). nil without
	// crew.
	crew map[string]crewRef
}

// Ep is one episode at the season/index Plex's scanner gives the file.
type Ep struct {
	Season, Index int
	Title         string // picked per EPISODE_TITLES (episode_titles.go)
	Summary       string
	Date          string
	Thumb         string
	Minutes       int
	Directors     []string // per EPISODE_CREW_SOURCES (applyCrew)
	Writers       []string
	Producers     []string

	scores   scores            // the episode's audience scores (SCORE_SOURCES), from its paired lists
	imdbHow  imdb.How          // how its IMDb score was found, or why there is none (imdbMatch), for the match report
	imdbAt   imdb.Slot         // the IMDb episode it was matched with, for the match report; zero for none
	titles   map[string]string // source -> its title for this episode
	titleSrc string            // source of Title, for the match report
	pairs    map[string]string // source -> the episode there ("S01E05", "15207 · 3"), for the match report
	anyTitle string            // AniDB title in any language: last resort
	listed   tvdbSpot          // /tvdb: season and in-season number on the episode list
	tvdbEp   int               // the TheTVDB episode it is paired with (0 = none): its crew record's id
	// listIndex: /anidb: the episode's number in Anime-Lists' mapping
	// (sources.AniDBEpisode.ListIndex); 0 = Index.
	listIndex int
	src       epSources // where the values above came from, for the match report
}

// srcCode names the source of an episode's value, for the match report. A
// byte: noting it allocates nothing, so it is noted with the reports off too.
type srcCode uint8

const (
	srcNone srcCode = iota
	srcAniDB
	srcTVDB
	srcTMDB
	srcShow // a movie's episode takes the show's
	srcPlex
)

func (c srcCode) name() string {
	return [...]string{"", "anidb", "tvdb", "tmdb", "show", "plex"}[c]
}

// epSources is where an episode's values came from (its title's source is
// Ep.titleSrc). Each is set where the value is; one left on a value that
// ended up empty means nothing.
type epSources struct {
	summary, date, thumb, minutes, directors, writers, producers srcCode
}

// mapIndex is the number the mapping knows the episode by.
func (e *Ep) mapIndex() int { return cmp.Or(e.listIndex, e.Index) }

// Seasons returns the season numbers, ascending (0 = Specials first).
func (s *Show) Seasons() []int {
	out := make([]int, 0, len(s.Episodes))
	for n := range s.Episodes {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func (s *Show) Episode(season, index int) *Ep {
	for i := range s.Episodes[season] {
		if s.Episodes[season][i].Index == index {
			return &s.Episodes[season][i]
		}
	}
	if s.Placeholders && (season == 0 || season == 1) && index > 0 {
		return &Ep{Season: season, Index: index}
	}
	return nil
}

// hasSeason: season n is in the built show (a placeholder show has season 0
// whether or not it has specials).
func (s *Show) hasSeason(n int) bool {
	_, ok := s.Episodes[n]
	return ok || (s.Placeholders && n == 0)
}

func (s *Show) eachEpisode(f func(*Ep)) {
	for n := range s.Episodes {
		for i := range s.Episodes[n] {
			f(&s.Episodes[n][i])
		}
	}
}

// anidbDetails is AniDB's answer for a show build's anime: its details, or
// why there are none. Both builds read it, so the rule for when a show
// without details is complete, and the log lines saying so, live here.
type anidbDetails struct {
	a   *sources.AniDBAnime
	err error // why a is nil
	// blocked: a is nil because the anime is in its 24 h block after an
	// AniDB error (zero = not). The block itself is logged once, at Info
	// (sources.AniDB).
	blocked time.Time
	off     bool // AniDB is not set up
}

// anidbDetailsOf asks AniDB for aid (within its fair use rules) and says why
// it gave nothing.
func (p *Provider) anidbDetailsOf(ctx context.Context, aid int) anidbDetails {
	a, err := p.anidb.Anime(ctx, aid)
	d := anidbDetails{a: a, err: err, off: !p.anidb.Enabled()}
	if a == nil && !d.off {
		if until, blocked := p.anidb.BlockedUntil(aid); blocked {
			d.blocked = until
		}
	}
	return d
}

// final: no rebuild can bring more from AniDB soon. Without ANIDB_CLIENT, or
// while the anime is in its 24 h block, there are no details to wait for: the
// show is complete as it is, not rebuilt every 2 minutes.
func (d anidbDetails) final() bool { return d.a != nil || d.off || !d.blocked.IsZero() }

// missingWords: what a build logs when AniDB gave no details, by why. A
// build's words are fixed strings, so logging builds none per call.
type missingWords struct{ blocked, retry, off string } // off "" = not logged

var (
	anidbShowMissing = missingWords{
		blocked: "AniDB details not available; using titles, other sources and placeholder episodes until the anime's 24 h block ends",
		retry:   "AniDB details not available; using titles, other sources and placeholder episodes, retried in 2 min",
		off:     "AniDB not configured; using titles, other sources and placeholder episodes",
	}
	tvdbShowMissing = missingWords{
		blocked: "AniDB details not available; using titles and other sources until the anime's 24 h block ends",
		retry:   "AniDB details not available; using titles and other sources, retried in 2 min",
	}
)

// logMissing logs why there are no details (nothing when there are).
func (d anidbDetails) logMissing(aid int, w *missingWords) {
	switch {
	case d.a != nil:
	case !d.blocked.IsZero():
		slog.Debug(w.blocked, "aid", aid, "blocked_until", d.blocked.Format(time.RFC3339), "why", d.err)
	case !d.off:
		slog.Info(w.retry, "aid", aid, "why", d.err)
	case w.off != "":
		slog.Debug(w.off, "aid", aid)
	}
}

// buildAniDB: season 1 holds every regular episode (1..n, absolute); season 0
// holds specials, openings (101+), endings (151+), trailers (201+)...
// An AniDB movie is a one-episode entry, so it becomes S01E01. The ledger
// returned holds what the build missed.
func (p *Provider) buildAniDB(ctx context.Context, aid int) (*Show, misses, error) {
	if p.unknownAID(aid) {
		return nil, misses{}, fmt.Errorf("anidb %d %w: not in AniDB's title list", aid, errUnknownAID)
	}
	entry := p.lists.ByAID(aid)
	x := p.imdbIndex() // once: the show's IMDb score and its episodes' come from one index
	lists := p.episodeLists(ctx, entry, x)
	var early group
	defer early.Wait()
	ahead, cached := p.listsEarly(aid, entry)
	if ahead {
		lists.start(&early, cached)
	}
	d := p.anidbDetailsOf(ctx, aid)
	a := d.a
	titles := p.showTitles(aid, a)
	if len(titles) == 0 {
		return nil, misses{}, fmt.Errorf("anidb %d %w: %v", aid, errUnknownAID, d.err)
	}
	var m misses
	s := &Show{Root: fmt.Sprintf("anidb-%d", aid), Episodes: map[int][]Ep{}, anidbBlocked: d.blocked, phase: a.Phase(p.now())}
	lists.settle(s.phase)
	s.Title, s.OriginalTitle = p.showTitle(titles), p.originalTitle(titles)
	// movie: TheMovieDb's movie, by the mapping alone (mapping.Entry.Movie),
	// so the GUIDs and TheMovieDb id are the same with and without AniDB
	// details. isMovie: the show is one movie episode (AniDB's type too).
	tmdbID, movie := entry.TMDB.ID, entry.Movie()
	if movie {
		tmdbID = entry.TMDBMovie
	}
	isMovie := movie || a != nil && a.IsMovie()
	// A special-only entry isn't its TheTVDB series: its episodes carry
	// their TheTVDB specials' GUIDs instead (episodeItem).
	special := entry.SpecialOnly()
	if entry.TVDB.ID > 0 && !movie && !special {
		s.Guids = append(s.Guids, fmt.Sprintf("tvdb://%d", entry.TVDB.ID))
	}
	s.addGuids(tmdbID, entry.IMDB)
	s.episodeGuids = special

	if a == nil {
		d.logMissing(aid, &anidbShowMissing)
		if !d.final() {
			m.add(missAniDBDetails)
		}
		s.Episodes[1] = nil
		if special { // at their spots in TheTVDB's specials, filled from there (fillEpisodes)
			s.Episodes[1] = p.specialEpisodes(entry, isMovie)
		}
		s.Placeholders = true
	} else {
		averageRuntime(s, a)
		for _, e := range a.Episodes {
			title, anyTitle := p.anidbEpisodeTitle(e.Titles)
			ep := Ep{Season: e.Season, Index: e.Index, Summary: e.Summary, Date: e.AirDate, Minutes: e.Minutes,
				anyTitle: anyTitle, listIndex: e.ListIndex(), src: epSources{summary: srcAniDB, date: srcAniDB, minutes: srcAniDB}}
			ep.setTitle("anidb", title)
			s.Episodes[e.Season] = append(s.Episodes[e.Season], ep)
		}
		if len(s.Episodes[1]) == 0 {
			s.Episodes[1] = nil
		}
	}

	// Each site's series-level data describes the entry when it starts its
	// series there: TheTVDB's and TheMovieDb's seasons may split differently.
	ss := p.newSources(ctx, aid, entry, entry.TVDB.ID, tmdbID, movie,
		firstEntry{tvdb: p.lists.StartsShow("tvdb", aid), tmdb: movie || p.lists.StartsShow("tmdb", aid)}, s.phase)
	ss.imdb = x
	ss.setAniDB(ctx, a, entry)
	ss.anidbTargets(entry, plexSeasons(s)) // before fillEpisodes runs: it doesn't add seasons
	var wg group
	defer wg.Wait() // when a panic skips the Wait below (group)
	var photos crewPhotos
	if a != nil && !a.IsMovie() || special { // a special-only movie is paired too: it is a TheTVDB special
		wg.Go(func() { p.fillEpisodes(ctx, s, entry, lists, &photos) })
	}
	ss.fill(s)
	ss.fillSeasons(s)
	ss.finish(s)
	wg.Wait()
	m.merge(&ss.miss)
	m.merge(&lists.miss)
	if special && a == nil {
		finishSpecial(s)
	}
	// The fields and the episodes are in, and the episodes are the ones
	// sent: no photo is learned for a person of an episode dropped above.
	p.finishCrew(s, ss, &photos)
	p.pickEpisodeTitles(s)
	if s.OriginalTitle == s.Title {
		s.OriginalTitle = ""
	}
	if isMovie && len(s.Episodes[1]) == 0 { // a placeholder movie: its one episode is still the movie
		s.Episodes[1] = []Ep{{Season: 1, Index: 1}}
	}
	if isMovie && len(s.Episodes[1]) == 1 { // the movie itself: show its own title and summary
		ep := &s.Episodes[1][0]
		if strings.TrimSpace(s.Summary) != "" { // firstOf takes the show's
			ep.src.summary = srcShow
		}
		ep.Title, ep.Summary = s.Title, firstOf(s.Summary, ep.Summary)
		ep.titleSrc = "show" // for the match report: the show's title, not the episode source picked above
		ep.takeShowScores(s.scores)
		if special && a == nil {
			s.Summary = firstOf(s.Summary, ep.Summary) // what no source gave: TheTVDB's special's
		}
	}
	return s, m, nil
}

// unknownAID: neither the loaded title list nor AniDB's cache knows the aid,
// so AniDB isn't asked: a made-up id would only spend its daily limit. An
// entry newer than the last title dump waits for the next one (daily).
// Before the title list has loaded, AniDB is asked as before.
func (p *Provider) unknownAID(aid int) bool {
	if !p.anidb.Enabled() || !p.titles.Ready() || len(p.titles.Of(aid)) > 0 {
		return false
	}
	a, _ := p.anidb.Peek(aid)
	return a == nil
}

// maxSpecialEpisodes caps how many episodes specialEpisodes guesses.
const maxSpecialEpisodes = 12

// specialEpisodes: without AniDB details, a special-only entry's episodes
// (mapping.Entry.SpecialOnly), bare, at their AniDB numbers in season 1, for
// fillEpisodes to pair with TheTVDB's specials. AniDB's episode count is
// unknown: a movie has one, an OVA runs up to the spot of the series' next
// entry in the specials (one episode when there is none), plus any episode
// an exception places.
func (p *Provider) specialEpisodes(e mapping.Entry, movie bool) []Ep {
	n := 1
	if !movie {
		next := 0
		for _, aid := range p.lists.AIDsForTVDB(e.TVDB.ID) {
			o := p.lists.ByAID(aid).TVDB
			if aid != e.AID && o.Mapped && o.Season == 0 && o.Offset > e.TVDB.Offset && (next == 0 || o.Offset < next) {
				next = o.Offset
			}
		}
		if next > 0 {
			n = min(next-e.TVDB.Offset, maxSpecialEpisodes)
		}
		for _, m := range e.TVDB.Episodes {
			if m.AniDBSeason == 1 && m.Ep > 0 && m.AniDBEp <= maxSpecialEpisodes {
				n = max(n, m.AniDBEp)
			}
		}
	}
	eps := make([]Ep, n)
	for i := range eps {
		eps[i] = Ep{Season: 1, Index: i + 1}
	}
	return eps
}

// finishSpecial: a special-only show built without AniDB details keeps the
// episodes TheTVDB's specials had (the rest stay placeholders), and takes
// their runtime and first air date where no source gave the show's.
func finishSpecial(s *Show) {
	s.Episodes[1] = slices.DeleteFunc(s.Episodes[1], func(e Ep) bool { return e.tvdbEp == 0 })
	total, n := 0, 0
	for _, e := range s.Episodes[1] {
		if e.Minutes > 0 {
			total, n = total+e.Minutes, n+1
		}
		if s.Date == "" && e.Date != "" {
			s.Date = e.Date
		}
	}
	if s.Minutes == 0 && n > 0 {
		s.Minutes = total / n
	}
}

// showTitles: an entry's AniDB titles, from its details, else (a nil) from
// the title dump.
func (p *Provider) showTitles(aid int, a *sources.AniDBAnime) []anidb.Title {
	if a != nil {
		return a.Titles
	}
	return p.titles.Of(aid)
}

// addGuids adds the TheMovieDb (tmdbID 0 = none) and IMDb GUIDs.
func (s *Show) addGuids(tmdbID int, imdb string) {
	if tmdbID > 0 {
		s.Guids = append(s.Guids, fmt.Sprintf("tmdb://%d", tmdbID))
	}
	if strings.HasPrefix(imdb, "tt") {
		s.Guids = append(s.Guids, "imdb://"+imdb)
	}
}

// showTitle picks the AniDB show title per TITLE_LANGS / TITLE_OFFICIAL_ONLY.
func (p *Provider) showTitle(titles []anidb.Title) string {
	return anidb.PickTitle(titles, p.cfg.TitleLangs, p.cfg.TitleOfficialOnly)
}

// originalTitle picks the AniDB original title per ORIGINAL_TITLE_LANGS
// (official titles only; "" when none of the languages has one).
func (p *Provider) originalTitle(titles []anidb.Title) string {
	return anidb.FindTitle(titles, p.cfg.OriginalTitleLangs, true)
}

// averageRuntime sets the show's runtime: the average of AniDB's regular
// episodes (everything else is picked per setting in fields.go).
func averageRuntime(s *Show, a *sources.AniDBAnime) {
	total, n := 0, 0
	for _, e := range a.Episodes {
		if e.Season == 1 && e.Minutes > 0 {
			total, n = total+e.Minutes, n+1
		}
	}
	if n > 0 {
		s.Minutes = total / n
	}
}

// listRuntime: the average runtime of an episode list's regular episodes
// (0 = none has one), for a /tvdb show without AniDB's.
func listRuntime(eps []sources.Episode) int {
	total, n := 0, 0
	for _, e := range eps {
		if e.Season > 0 && e.Minutes > 0 {
			total, n = total+e.Minutes, n+1
		}
	}
	if n == 0 {
		return 0
	}
	return total / n
}

// buildTVDB: seasons follow TheTVDB, but every regular episode keeps its
// absolute number: if season 1 ends at 25, season 2 starts at 26
// (Season 02/Show - S02E26.mkv). Specials stay in season 0 with TVDB numbers.
// Show texts come from AniDB (first entry of the series) when known. The
// episode list always comes from TheTVDB: the mapping places AniDB entries
// on TheTVDB's seasons, and TheMovieDb often splits them differently.
// buildShow calls it only with TheTVDB set up. The ledger returned holds
// what the build missed.
func (p *Provider) buildTVDB(ctx context.Context, tvdbID int) (*Show, misses, error) {
	var m misses
	s := &Show{Root: fmt.Sprintf("tvdb-%d", tvdbID), Episodes: map[int][]Ep{}, Guids: []string{fmt.Sprintf("tvdb://%d", tvdbID)}}
	aid := p.lists.FirstAID(tvdbID)
	entry := p.lists.ByAID(aid)
	tmdbShow := p.tmdbShowOf(ctx, tvdbID, entry)
	b := newTVDBBuild(tvdbID, aid)
	x := p.imdbIndex() // once: the show's IMDb score and its episodes' come from one index
	series, _ := p.imdbTitles(entry)
	b.imdbEps, b.imdbFix = x.Episodes(series), p.imdb.Fix(series)
	b.startTMDB(ctx, p, tmdbShow) // while TheTVDB's episode list downloads
	defer b.started.Wait()        // a failed build too: nothing it started outlives it

	var wg group
	defer wg.Wait() // a failed build too: AniDB's answer is cached for the next
	var d anidbDetails
	if aid > 0 {
		wg.Go(func() {
			d = p.anidbDetailsOf(ctx, aid)
			d.logMissing(aid, &tvdbShowMissing)
		})
	}
	eps, phase, epsErr := p.tvdb.Episodes(ctx, tvdbID)
	tmdbID, findErr := tmdbShow()
	if findErr != nil && !fetch.IsNotFound(findErr) {
		m.add(missTMDBLookup)
		slog.Info("TMDB show for the TVDB id not available; rebuilt in 2 min", "root", s.Root, "err", findErr)
	}
	if errors.Is(epsErr, sources.ErrIncomplete) {
		m.add(missTVDBEpisodes) // part of the episode list is missing
		slog.Info("episode list incomplete; using what came back, rebuilt in 2 min", "root", s.Root, "err", epsErr)
	}
	if len(eps) == 0 {
		if epsErr == nil || fetch.IsNotFound(epsErr) {
			return nil, misses{}, fmt.Errorf("tvdb %d: %w; use /anidb for it (or /auto)", tvdbID, errNoEpisodes)
		}
		return nil, misses{}, fmt.Errorf("tvdb %d: no episode list from TheTVDB: %w", tvdbID, epsErr)
	}
	s.addGuids(tmdbID, entry.IMDB)

	own := sharedAbsolute(eps) // TheTVDB's own numbers, before FillAbsolute gives the rest
	sources.FillAbsolute(eps)
	p.warnSharedAbsolute(tvdbID, eps, own)
	b.tmdbID, b.eps, b.partial = tmdbID, eps, errors.Is(epsErr, sources.ErrIncomplete)
	s.phase = phase
	episodesFromList(s, b)
	// What doesn't depend on AniDB's answer starts before it is in, as that
	// can take seconds (its fair-use gap): TheTVDB's crew records (with tvdb
	// first in EPISODE_CREW_SOURCES), and TheTVDB's and TheMovieDb's show
	// fields and art (TheMovieDb's episode list is on its way).
	b.start(ctx, p, s.phase)
	ss := p.newSources(ctx, aid, entry, tvdbID, tmdbID, false, firstEntry{true, true}, s.phase)
	ss.imdb = x
	ss.tvdbTargets(plexSeasons(s))
	defer ss.earlyWG.Wait() // when a panic keeps the build from warm's Wait (group)
	ss.warmEarly()
	wg.Wait()
	a := d.a
	b.first = a
	ss.setAniDB(ctx, a, entry)
	s.OriginalTitle = p.originalTitle(p.showTitles(aid, a)) // without details, from the title dump
	if a != nil {
		averageRuntime(s, a)
	} else if aid > 0 && !d.final() {
		// AniDB details missing: rebuild soon (anidbDetails.final). Also for
		// an entry the title dump doesn't list yet: a new one, which AniDB
		// has before the next dump.
		m.add(missAniDBDetails)
	}
	if s.Minutes == 0 { // no AniDB details, or no runtimes there
		s.Minutes = listRuntime(b.eps)
	}
	p.enrichTVDB(ctx, s, b, ss)
	m.merge(&ss.miss)
	m.merge(&b.miss)
	finishTVDB(s, b)
	return s, m, nil
}

// tmdbShowOf returns, once, a /tvdb show's TMDB show: from the mapping, else
// looked up on TMDB. Not looked up when no setting lists tmdb: nothing would
// be asked of the show (its tmdb:// GUID then comes from the mapping alone).
func (p *Provider) tmdbShowOf(ctx context.Context, tvdbID int, entry mapping.Entry) func() (int, error) {
	return sync.OnceValues(func() (int, error) {
		defer keepStack()
		if entry.TMDB.ID == 0 && p.tmdb.Enabled() && p.cfg.Listed("tmdb") {
			return p.tmdb.TVFromTVDB(ctx, tvdbID)
		}
		return entry.TMDB.ID, nil
	})
}

// episodesFromList adds the episode list's episodes to s, at their season
// and absolute number (specials at their number), with the list's title
// and crew (TheTVDB's, which applyCrew places in EPISODE_CREW_SOURCES'
// order).
func episodesFromList(s *Show, b *tvdbBuild) {
	for _, e := range b.eps {
		ep := Ep{Season: e.Season, Index: e.Absolute, Summary: e.Summary, Date: e.Aired,
			Thumb: e.Thumb, Minutes: e.Minutes, Directors: e.Directors, Writers: e.Writers, Producers: e.Producers,
			listed: tvdbSpot{season: e.Season, number: e.Number}, tvdbEp: e.ID,
			src: epSources{summary: srcTVDB, date: srcTVDB, thumb: srcTVDB, minutes: srcTVDB}}
		if e.Season == 0 {
			ep.Index = e.Number
		}
		ep.setTitle("tvdb", e.Title)
		s.Episodes[ep.Season] = append(s.Episodes[ep.Season], ep)
	}
	for n := range s.Episodes {
		slices.SortStableFunc(s.Episodes[n], func(a, b Ep) int { return cmp.Compare(a.Index, b.Index) }) // sort.Slice allocates
	}
}

// absPair is the pair of regular episodes sharedAbsolute reports: positions
// in the list, and how many episodes repeat a number an earlier one has
// (0: none, and first and second mean nothing).
type absPair struct {
	first, second, repeats int
	sameSeason             bool
}

// sharedAbsolute finds regular episodes of a list (season 1 and up) whose
// absolute number an earlier one has. It reports a pair inside one season
// when there is one, since only that one hides an episode: the first such
// pair in list order (by the later episode, then the earlier). Else the
// first pair across seasons. An episode without a number (0) is skipped.
func sharedAbsolute(eps []sources.Episode) absPair {
	regular := func(i int) bool { return eps[i].Season > 0 && eps[i].Absolute > 0 }
	// A list is nearly always in increasing order: a list without a repeat
	// then costs one pass and nothing else.
	last, ordered := 0, true
	for i := range eps {
		if regular(i) {
			if eps[i].Absolute <= last {
				ordered = false
				break
			}
			last = eps[i].Absolute
		}
	}
	if ordered {
		return absPair{}
	}
	// Out of order: compared in place, as a map would allocate.
	var first, same absPair
	repeats := 0
	for j := range eps {
		if !regular(j) {
			continue
		}
		counted := false
		for i := range j {
			if !regular(i) || eps[i].Absolute != eps[j].Absolute {
				continue
			}
			if !counted {
				counted = true
				repeats++
				if first.repeats == 0 {
					first = absPair{first: i, second: j, repeats: 1, sameSeason: eps[i].Season == eps[j].Season}
				}
			}
			if eps[i].Season == eps[j].Season && same.repeats == 0 {
				same = absPair{first: i, second: j, repeats: 1, sameSeason: true}
			}
			if same.repeats > 0 {
				break // nothing more to learn from this episode
			}
		}
	}
	p := first
	if same.repeats > 0 {
		p = same
	}
	p.repeats = repeats
	return p
}

// warnSharedAbsolute warns when two regular episodes of a series' TheTVDB
// list (after FillAbsolute) have one absolute number. Inside one season,
// Show.Episode finds only the first of them, so the other can't be had.
// Across seasons both are found through their season, but they share one
// spot when paired with AniDB and TheMovieDb. Which episode wins is left as
// it is: the line is for finding real cases. own is the list's pair before
// FillAbsolute (TheTVDB's own numbers: FillAbsolute fills only the zeros),
// which tells whether the pair reported is TheTVDB's own or one
// FillAbsolute made. Logged at most once per 10 minutes per series: Plex
// asks for a show again and again, and an incomplete one is rebuilt every
// 2 minutes.
func (p *Provider) warnSharedAbsolute(tvdbID int, eps []sources.Episode, own absPair) {
	r := sharedAbsolute(eps)
	if r.repeats == 0 || !p.absLogged.due(strconv.Itoa(tvdbID)) {
		return
	}
	// The same rule picks both pairs, and the list's own numbers are a part
	// of the filled ones, so the reported pair is TheTVDB's own exactly
	// when the own pass found that same pair.
	isOwn := own.repeats > 0 && own.first == r.first && own.second == r.second
	slog.Warn("two episodes of TheTVDB's list have the same absolute number",
		"tvdb", tvdbID, "absolute", eps[r.first].Absolute, "first", spotName(eps[r.first]), "second", spotName(eps[r.second]),
		"same_season", r.sameSeason, "own", isOwn, "repeats", r.repeats)
}

// enrichTVDB adds the episode titles and crew and the show-level fields (ss:
// the show's sources, its targets set). They touch different parts of s, so
// both are fetched at once. TheMovieDb's episode list is fetched once, for
// the titles, the crew and the season posters, when a setting asks it for
// one of them (tvdbBuild.tmdbOn). What the episodes miss (other AniDB
// entries or episode crew still being fetched, a list that failed) is
// recorded in b.miss, what the show fields miss in ss.miss.
func (p *Provider) enrichTVDB(ctx context.Context, s *Show, b *tvdbBuild, ss *showSources) {
	var wg group
	defer wg.Wait() // when a panic skips the Wait below (group)
	var pairs map[int]int
	wg.Go(func() {
		b.tmdbEps.get(&b.miss) // waits for TheMovieDb's episode list (startTMDB fetches it)
		pr := p.tvdbEpisodeTitles(ctx, s, b)
		p.tvdbPlexTitles(ctx, s, b)
		pairs = tmdbSeasonPairs(s, b.tmdbEps.get(&b.miss), pr)
		p.pickEpisodeTitles(s)
		p.episodeCrew(ctx, s, pairedList[tmdbSite]{b.tmdbEps.get(&b.miss), pr.otherAt}, &b.plex, &b.crew, &b.photos, &b.miss)
		tvdbIMDbScores(s, b, b.plex.list, p.now()) // after Plex's list is read, if it is: its episodes are anchors
	})
	ss.fill(s) // the seasons' TheTVDB art is fetched with the show's
	wg.Wait()
	p.finishCrew(s, ss, &b.photos) // the fields and the episodes are in
	ss.pairTMDB(pairs, b.tmdbEps.get(&b.miss).posters)
	ss.fillSeasons(s)
	ss.finish(s)
}

// finishTVDB fills what no source gave: a title, and the first regular
// episode's air date as the show's.
func finishTVDB(s *Show, b *tvdbBuild) {
	if strings.TrimSpace(s.Title) == "" {
		s.Title = fmt.Sprintf("TVDB %d", b.tvdbID)
	}
	if s.OriginalTitle == s.Title {
		s.OriginalTitle = ""
	}
	if s.Date == "" {
		for _, e := range b.eps {
			if e.Season > 0 && e.Aired != "" {
				s.Date = e.Aired
				break
			}
		}
	}
}

func firstOf(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// fullDate: AniDB dates may be "2004" or "2004-05"; Plex wants YYYY-MM-DD.
func fullDate(d string) string {
	switch len(d) {
	case 4:
		return d + "-01-01"
	case 7:
		return d + "-01"
	}
	return d
}
