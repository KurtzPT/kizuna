package sources

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"kizuna/internal/fetch"
)

const (
	tmdbAPI = "https://api.themoviedb.org/3"
	tmdbImg = "https://image.tmdb.org/t/p/original"
)

// TMDB is a minimal TheMovieDb v3 client.
type TMDB struct {
	f    *fetch.Client
	key  string
	keys *keyCheck
	// shows, seasons: a show's season list and its season files, decoded
	// once per file (several reads of one build, and the entries of one
	// series built one after the other, read the same files), by cache key.
	shows   *fetch.Memo[string, *tmdbShow]
	seasons *fetch.Memo[string, *tmdbSeasonFile]
}

func NewTMDB(f *fetch.Client, key string) *TMDB {
	f.Throttle("api.themoviedb.org", 50*time.Millisecond)
	return &TMDB{f: f, key: key, keys: newKeyCheck("TMDB", "TMDB_API_KEY"),
		shows: fetch.NewMemo[string, *tmdbShow](sharedFor, 0), seasons: fetch.NewMemo[string, *tmdbSeasonFile](sharedFor, 0)}
}

func (t *TMDB) Enabled() bool { return t != nil && t.key != "" } // nil = not set up

// get reads one answer of TheMovieDb. Its twin is tmdbSharedAs: the request
// they send must stay the same.
func (t *TMDB) get(ctx context.Context, r fetch.Request, out any) error {
	if !t.Enabled() {
		return fmt.Errorf("tmdb: no api key")
	}
	return t.keys.getJSON(ctx, t.f, r, out)
}

// tmdbSharedAs is t.get for a value its callers share and only read, kept
// in m. Its twin is get: see there.
func tmdbSharedAs[T any](ctx context.Context, t *TMDB, m *fetch.Memo[string, *T], r fetch.Request) (*T, error) {
	if !t.Enabled() {
		return nil, fmt.Errorf("tmdb: no api key")
	}
	return sharedJSON(ctx, t.keys, t.f, m, r)
}

func (t *TMDB) request(path, query, key string, ttl time.Duration) fetch.Request {
	return fetch.Request{URL: fmt.Sprintf("%s%s?api_key=%s%s", tmdbAPI, path, t.key, query), Key: key, TTL: ttl}
}

// Each record's life: short while the show airs, finishedLife (plus a stagger
// by its key) once it is finished (Phase.Life).
const (
	tvShortLife      = 2 * 24 * time.Hour // a show's season list and a season's file
	detailsShortLife = 7 * 24 * time.Hour // Details and Art
)

// record is request for one of TheMovieDb's records (a show, a movie, a
// season, their images), whose 404 says TheMovieDb has no such record. That
// 404 is remembered a day: a build reads a record from several places (a
// movie's text and its details share one), so each would ask again, at every
// build. Not for find, which answers an unknown id with an empty list.
func (t *TMDB) record(path, query, key string, ttl time.Duration) fetch.Request {
	r := t.request(path, query, key, ttl)
	r.NotFound, r.NotFoundTTL = only404, noneTTL
	return r
}

// findTTL: how long TMDB's answer for a TVDB id is kept. An empty one (the
// show isn't linked on TMDB yet) is asked again once it is findNoneTTL old,
// as Plex's match is, so a new show gets TMDB's fields soon after it is linked.
const (
	findTTL     = 30 * 24 * time.Hour
	findNoneTTL = 24 * time.Hour
)

// TVFromTVDB finds the TMDB TV id for a TVDB id (0 if none).
func (t *TMDB) TVFromTVDB(ctx context.Context, tvdb int) (int, error) {
	type found struct {
		TV []struct {
			ID int `json:"id"`
		} `json:"tv_results"`
	}
	var r found
	path, query, key := fmt.Sprintf("/find/%d", tvdb), "&external_source=tvdb_id", fmt.Sprintf("tmdb/find-tvdb-%d.json", tvdb)
	err := t.get(ctx, t.request(path, query, key, findTTL), &r)
	if err == nil && len(r.TV) == 0 && askNoneAgain(t.f, key, findNoneTTL, findTTL) {
		// A failed re-ask (the copy pruned in between) keeps the empty
		// answer: it is still TMDB's, and the show stays complete.
		var again found
		if t.get(ctx, t.request(path, query, key, findNoneTTL), &again) == nil {
			r = again
		}
	}
	if len(r.TV) == 0 {
		return 0, err
	}
	return r.TV[0].ID, err
}

// tmdbVotes is the audience score a TheMovieDb record (a show, a movie, an
// episode) carries: the average of its votes, out of 10.
type tmdbVotes struct {
	Average float64 `json:"vote_average"`
	Count   int     `json:"vote_count"`
}

// score is the average. Whatever TheMovieDb sends without votes is no score.
func (v tmdbVotes) score() float64 {
	if v.Count <= 0 {
		return 0
	}
	return v.Average
}

// tmdbShow is the part of a TMDB TV show we use.
type tmdbShow struct {
	Name     string       `json:"name"`
	Overview string       `json:"overview"`
	Seasons  []tmdbSeason `json:"seasons"`
	tmdbVotes
}

// tmdbSeason is one season a TMDB TV show lists.
type tmdbSeason struct {
	Number int `json:"season_number"`
}

// tv reads a show's name, overview and season list. Details asks TMDB the
// same endpoint (with credits and ratings appended), but the two stay
// apart, unlike a movie's: the season list must stay as fresh as the
// season files it leads to (tvShortLife), while the details answer is big
// (aggregate_credits lists the cast and crew of every season) and kept longer (detailsShortLife). One file
// would mean that big answer every 2 days, also for the episode lists
// (EpisodesAndPosters), which need only the seasons. Its Seasons are
// shared (TMDB.shows): read them, don't change them.
func (t *TMDB) tv(ctx context.Context, id int, ph Phase) (tmdbShow, error) {
	key := fmt.Sprintf("tmdb/tv-%d.json", id)
	s, err := tmdbSharedAs(ctx, t, t.shows, t.record(fmt.Sprintf("/tv/%d", id), "&language=en-US", key, ph.Life(tvShortLife, key)))
	if err != nil {
		return tmdbShow{}, err
	}
	return *s, nil
}

// Text returns the English title and overview of a TV show or a movie, and
// its audience score (0 = none). A movie's come from its Details request
// and file: one request for all. A show's come from its season list (tv),
// which the season lookups read anyway.
func (t *TMDB) Text(ctx context.Context, id int, movie bool, ph Phase) (name, overview string, score float64, err error) {
	if !movie {
		s, err := t.tv(ctx, id, ph)
		return s.Name, s.Overview, s.score(), err
	}
	var m struct {
		Title    string `json:"title"`
		Overview string `json:"overview"`
		tmdbVotes
	}
	err = t.get(ctx, t.details(id, true, ph), &m)
	return m.Title, m.Overview, m.score(), err
}

// details is the request of a show's or movie's Details, with its people
// and ratings appended.
func (t *TMDB) details(id int, movie bool, ph Phase) fetch.Request {
	if movie {
		key := fmt.Sprintf("tmdb/movie-%d-details.json", id)
		return t.record(fmt.Sprintf("/movie/%d", id), "&language=en-US&append_to_response=credits,release_dates", key, ph.Life(detailsShortLife, key))
	}
	key := fmt.Sprintf("tmdb/tv-%d-details.json", id)
	return t.record(fmt.Sprintf("/tv/%d", id), "&language=en-US&append_to_response=aggregate_credits,content_ratings", key, ph.Life(detailsShortLife, key))
}

// Details returns genres, people, studio, content rating (US preferred) and
// first air / release date of a TV show or a movie, in one request.
func (t *TMDB) Details(ctx context.Context, id int, movie bool, ph Phase) (Details, error) {
	type person struct {
		Name    string `json:"name"`
		Profile string `json:"profile_path"`
		Order   int    `json:"order"`
		// TV (aggregate_credits)
		Roles []struct {
			Character string `json:"character"`
		} `json:"roles"`
		Jobs []struct {
			Job string `json:"job"`
		} `json:"jobs"`
		Episodes int `json:"total_episode_count"`
		// movie (credits)
		Character  string `json:"character"`
		Job        string `json:"job"`
		Department string `json:"department"`
	}
	type credits struct {
		Cast []person `json:"cast"`
		Crew []person `json:"crew"`
	}
	var r struct {
		Genres []struct {
			Name string `json:"name"`
		} `json:"genres"`
		Companies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
		FirstAir  string  `json:"first_air_date"`
		Release   string  `json:"release_date"`
		Aggregate credits `json:"aggregate_credits"`
		Credits   credits `json:"credits"`
		TVRatings struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Rating  string `json:"rating"`
			} `json:"results"`
		} `json:"content_ratings"`
		Releases struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Dates   []struct {
					Cert string `json:"certification"`
				} `json:"release_dates"`
			} `json:"results"`
		} `json:"release_dates"`
	}
	if id == 0 {
		return Details{}, nil
	}
	if err := t.get(ctx, t.details(id, movie, ph), &r); err != nil {
		return Details{}, err
	}
	d := Details{Date: r.FirstAir}
	if movie {
		d.Date = r.Release
	}
	for _, g := range r.Genres {
		d.Genres = append(d.Genres, g.Name)
	}
	if len(r.Companies) > 0 {
		d.Studio = r.Companies[0].Name
	}

	c := r.Aggregate
	if movie {
		c = r.Credits
	}
	sort.SliceStable(c.Cast, func(i, j int) bool { return c.Cast[i].Order < c.Cast[j].Order })
	for i, p := range c.Cast {
		if i == 50 {
			break
		}
		role := p.Character
		if len(p.Roles) > 0 {
			role = p.Roles[0].Character
		}
		ps := Person{Name: p.Name, Role: role}
		if p.Profile != "" {
			ps.Photo = tmdbImg + p.Profile
		}
		d.Cast = append(d.Cast, ps)
	}
	// Anime crews list every episode director: keep the ones on the most episodes.
	sort.SliceStable(c.Crew, func(i, j int) bool { return c.Crew[i].Episodes > c.Crew[j].Episodes })
	for _, p := range c.Crew {
		if p.Profile != "" { // whatever the job: the episodes' crew photos
			d.CrewPhotos = crewPhoto(d.CrewPhotos, p.Name, tmdbImg+p.Profile)
		}
		jobs := []string{p.Job}
		for _, j := range p.Jobs {
			jobs = append(jobs, j.Job)
		}
		for _, job := range jobs {
			switch {
			case (job == "Director" || job == "Series Director") && len(d.Directors) < 5:
				d.Directors = appendNew(d.Directors, p.Name)
			case p.Department == "Writing" || job == "Series Composition" || job == "Writer" || job == "Original Story":
				if len(d.Writers) < 5 {
					d.Writers = appendNew(d.Writers, p.Name)
				}
			}
		}
	}

	for _, x := range r.TVRatings.Results {
		d.addRating(x.Country, x.Rating)
	}
	for _, x := range r.Releases.Results {
		for _, rd := range x.Dates {
			d.addRating(x.Country, rd.Cert)
		}
	}
	return d, nil
}

// EpisodesAndPosters returns all episodes of a TMDB show (seasons fetched in
// parallel), and the posters of each season that has any (SeasonArt's),
// read from the same files.
func (t *TMDB) EpisodesAndPosters(ctx context.Context, id int, ph Phase) ([]Episode, map[int][]string, error) {
	show, err := t.tv(ctx, id, ph)
	if err != nil {
		return nil, nil, err
	}
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		out     []Episode
		posters map[int][]string
		failed  []int // seasons that could not be had
		last    error
		panics  caught // a season's panic, raised again here: it fails the build, not the process
	)
	for _, s := range show.Seasons {
		wg.Add(1)
		go func(season int) {
			defer wg.Done()
			defer panics.keep()
			r, err := t.season(ctx, id, season, ph)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if !fetch.IsNotFound(err) { // a season TMDB lists but doesn't have: nothing to wait for
					failed, last = append(failed, season), err
				}
				return
			}
			if p := r.posters(); len(p) > 0 {
				if posters == nil {
					posters = map[int][]string{}
				}
				posters[season] = p
			}
			for _, e := range r.Episodes {
				ep := Episode{Season: season, Number: e.Number, Title: e.Name, Summary: e.Overview, Aired: e.Air, Minutes: e.Runtime,
					Score: e.score()}
				if e.Still != "" {
					ep.Thumb = tmdbImg + e.Still
				}
				for _, c := range e.Crew {
					if c.Profile != "" { // whatever the job; producers aren't read (TheMovieDb lists none)
						ep.Photos = crewPhoto(ep.Photos, c.Name, tmdbImg+c.Profile)
					}
					switch {
					case c.Job == "Director":
						ep.Directors = append(ep.Directors, c.Name)
					case c.Department == "Writing":
						ep.Writers = append(ep.Writers, c.Name)
					}
				}
				ep.Directors, ep.Writers = people(ep.Directors), people(ep.Writers)
				out = append(out, ep)
			}
		}(s.Number)
	}
	wg.Wait()
	panics.raise()
	sortEpisodes(out)
	if len(failed) > 0 {
		sort.Ints(failed)
		return out, posters, fmt.Errorf("%w: tmdb %d seasons %v: %v", ErrIncomplete, id, failed, last)
	}
	return out, posters, nil
}

// season reads one season file of a TV show, which EpisodesAndPosters, SeasonOverview
// and SeasonArt share: the season's images come appended to it (TMDB's
// append_to_response), so its posters cost no request of their own. It is
// decoded once per file and shared (TMDB.seasons): read it, don't change it.
func (t *TMDB) season(ctx context.Context, id, season int, ph Phase) (*tmdbSeasonFile, error) {
	key := fmt.Sprintf("tmdb/tv-%d-s%d-images.json", id, season) // files from before the images had none: not read
	// A season the show lists but TMDB answers 404 for is remembered a day
	// (record): the episode list, the season's text and its posters each
	// read the file, so each build would ask up to three times.
	r := t.record(fmt.Sprintf("/tv/%d/season/%d", id, season),
		"&language=en-US&append_to_response=images&include_image_language=en,ja,null", key, ph.Life(tvShortLife, key))
	return tmdbSharedAs(ctx, t, t.seasons, r)
}

// tmdbSeasonFile is what EpisodesAndPosters, SeasonOverview and SeasonArt
// read of a season file.
type tmdbSeasonFile struct {
	Overview string `json:"overview"`
	Episodes []struct {
		Number   int    `json:"episode_number"`
		Name     string `json:"name"`
		Overview string `json:"overview"`
		Air      string `json:"air_date"`
		Still    string `json:"still_path"`
		Runtime  int    `json:"runtime"`
		tmdbVotes
		Crew []struct {
			Job        string `json:"job"`
			Department string `json:"department"`
			Name       string `json:"name"`
			Profile    string `json:"profile_path"`
		} `json:"crew"`
	} `json:"episodes"`
	seasonImages
}

// SeasonOverview returns the English overview of a TV show's season, from
// the same request and cached file as the episode list. A season the show
// doesn't list gives none and costs no request (see listsSeason).
func (t *TMDB) SeasonOverview(ctx context.Context, id, season int, ph Phase) (string, error) {
	if ok, err := t.listsSeason(ctx, id, season, ph); !ok {
		return "", err
	}
	r, err := t.season(ctx, id, season, ph)
	if err != nil {
		return "", err
	}
	return r.Overview, nil
}

// SeasonArt returns the posters of a TV show's season, English or textless
// first, as TMDB orders them by votes. TMDB seasons have no backgrounds or
// logos. A season the show doesn't list gives none and costs no request.
func (t *TMDB) SeasonArt(ctx context.Context, id, season int, ph Phase) (Art, error) {
	if ok, err := t.listsSeason(ctx, id, season, ph); !ok {
		return Art{}, err
	}
	r, err := t.season(ctx, id, season, ph)
	if err != nil {
		return Art{}, err
	}
	return Art{Posters: r.posters()}, nil
}

// listsSeason: the show lists the season. One it doesn't (often Specials)
// isn't asked for: TMDB would answer 404, a request a day (see season)
// for nothing. The show's file is cached, and usually read already.
func (t *TMDB) listsSeason(ctx context.Context, id, season int, ph Phase) (bool, error) {
	show, err := t.tv(ctx, id, ph)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(show.Seasons, func(s tmdbSeason) bool { return s.Number == season }), nil
}

// seasonImages is the images part of a season file.
type seasonImages struct {
	Images struct {
		Posters []struct {
			FilePath string `json:"file_path"`
		} `json:"posters"`
	} `json:"images"`
}

func (r seasonImages) posters() []string {
	var out []string
	for _, p := range r.Images.Posters {
		out = append(out, tmdbImg+p.FilePath)
	}
	return out
}

// Art returns images of a TV show (movie=false) or a movie (movie=true),
// English or textless first, as TMDB orders them by votes.
func (t *TMDB) Art(ctx context.Context, id int, movie bool, ph Phase) (Art, error) {
	kind := "tv"
	if movie {
		kind = "movie"
	}
	var r struct {
		Posters []struct {
			FilePath string `json:"file_path"`
		} `json:"posters"`
		Backdrops []struct {
			FilePath string `json:"file_path"`
		} `json:"backdrops"`
		Logos []struct {
			FilePath string `json:"file_path"`
		} `json:"logos"`
	}
	if id == 0 {
		return Art{}, nil
	}
	key := fmt.Sprintf("tmdb/%s-%d-images.json", kind, id)
	if err := t.get(ctx, t.record(fmt.Sprintf("/%s/%d/images", kind, id), "&include_image_language=en,ja,null",
		key, ph.Life(detailsShortLife, key)), &r); err != nil {
		return Art{}, err
	}
	var a Art
	for _, p := range r.Posters {
		a.Posters = append(a.Posters, tmdbImg+p.FilePath)
	}
	for _, p := range r.Backdrops {
		a.Backgrounds = append(a.Backgrounds, tmdbImg+p.FilePath)
	}
	for _, p := range r.Logos {
		a.Logos = append(a.Logos, tmdbImg+p.FilePath)
	}
	return a, nil
}
