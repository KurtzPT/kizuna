package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"kizuna/internal/fetch"
)

// Episodes returns all episodes in aired ("official") order with English
// titles, sorted by season and number, and the series' phase by their dates
// (Airing when the list came back incomplete). The list judges its own life:
// its cached pages are read first, whatever their age and with no request
// (cachedPhase), and their dates set the life the list is then asked for
// with.
func (t *TVDB) Episodes(ctx context.Context, id int) ([]Episode, Phase, error) {
	keys := make([]string, 0, 2)
	key0 := pageKey(&keys, id, 0)
	ph := t.cachedPhase(t.isLegacy(), id, &keys)
	life := t.refetchedLife(id, ph.Life(episodesTTL, key0))
	eps, err := t.episodeList(ctx, t.useLegacy(ctx, key0, life), id, life, ph, &keys)
	if err != nil {
		return eps, Airing, err
	}
	return eps, episodesPhase(eps, time.Now()), nil
}

// CachedPhase is the phase of id's list by its cached pages (cachedPhase),
// with no request: for what a /tvdb build starts before the list is in.
func (t *TVDB) CachedPhase(id int) Phase {
	keys := make([]string, 0, 2)
	return t.cachedPhase(t.isLegacy(), id, &keys)
}

// cachedPhase is the phase of id's list by its cached pages, read whatever
// their age and with no request: v4's through the pages memo, so the request
// that follows doesn't parse them again; v3's from disk. A page missing or
// unreadable on the way: Airing, as it may hold the latest episodes.
func (t *TVDB) cachedPhase(legacy bool, id int, keys *[]string) Phase {
	var last time.Time
	latest := func(aired string) {
		if d, ok := LastDay(aired); ok && d.After(last) {
			last = d
		}
	}
	for page := 0; page < 50; page++ {
		var more, ok bool
		if legacy {
			more, ok = t.cachedPage3(episodesKey(id, page+1), latest) // v3 counts from 1
		} else {
			more, ok = t.cachedPage(pageKey(keys, id, page), latest)
		}
		if !ok {
			return Airing
		}
		if !more {
			break
		}
	}
	return PhaseAt(last, time.Now())
}

// cachedPage reads a cached v4 page through the pages memo, as GetShared
// keeps it, giving latest each episode's date.
func (t *TVDB) cachedPage(key string, latest func(string)) (more, ok bool) {
	key = cacheFolder(false) + key
	at, ok := t.f.CachedAt(key)
	if !ok {
		return false, false
	}
	r, keptAt, kept := t.pages.Get(key)
	if !kept || !keptAt.Equal(at) {
		data, mod, ok := t.f.CachedSince(key)
		if !ok {
			return false, false
		}
		r = new(tvdbEpisodePage)
		if json.Unmarshal(data, r) != nil {
			return false, false
		}
		t.pages.Put(key, mod, r)
	}
	for _, e := range r.episodes() {
		latest(e.Aired)
	}
	return r.Links.Next != nil && *r.Links.Next != "", true
}

// cachedPage3 reads a cached v3 page's dates.
func (t *TVDB) cachedPage3(key string, latest func(string)) (more, ok bool) {
	data, _, ok := t.f.CachedSince(cacheFolder(true) + key)
	if !ok {
		return false, false
	}
	var r struct {
		Data []struct {
			Aired string `json:"firstAired"`
		} `json:"data"`
		Links struct {
			Next *int `json:"next"`
		} `json:"links"`
	}
	if json.Unmarshal(data, &r) != nil {
		return false, false
	}
	for _, e := range r.Data {
		latest(e.Aired)
	}
	return r.Links.Next != nil, true
}

// pageKey is episodesKey(id, page), built once per call of Episodes (keys).
func pageKey(keys *[]string, id, page int) string {
	if page < len(*keys) {
		return (*keys)[page]
	}
	k := episodesKey(id, page)
	*keys = append(*keys, k)
	return k
}

// episodesPhase is a series' phase by its episode list: finished once its
// latest dated episode, one still to come included, aired endedFor ago; no
// dated episode: Airing.
func episodesPhase(eps []Episode, now time.Time) Phase {
	var last time.Time
	for i := range eps {
		if d, ok := LastDay(eps[i].Aired); ok && d.After(last) {
			last = d
		}
	}
	return PhaseAt(last, now)
}

// episodeList reads the list through v3 if legacy, else v4, its pages kept
// for ttl (keys: v4's, as pageKey builds them); ph sets v3's series
// record's life.
func (t *TVDB) episodeList(ctx context.Context, legacy bool, id int, ttl time.Duration, ph Phase, keys *[]string) ([]Episode, error) {
	if legacy {
		return t.episodes3(ctx, id, ttl, ph)
	}
	var out []Episode
	err := episodePages(id, 0, func(page int) (bool, error) {
		path := fmt.Sprintf("/series/%d/episodes/official/eng?page=%d", id, page)
		r, err := tvdbShared(ctx, t, t.pages, false, path, pageKey(keys, id, page), ttl)
		if err != nil {
			return false, err
		}
		for _, e := range r.episodes() {
			if e.Season == nil || e.Number == nil {
				continue
			}
			out = append(out, Episode{ID: e.ID, Season: *e.Season, Number: *e.Number, Absolute: e.Absolute, Title: e.Name,
				Summary: e.Overview, Aired: e.Aired, Thumb: artURL(e.Image), Minutes: e.Runtime})
		}
		return r.Links.Next != nil && *r.Links.Next != "", nil
	})
	sortEpisodes(out)
	return out, err
}

// tvdbEpisodePage is one page of a v4 episode list, as Episodes reads it.
type tvdbEpisodePage struct {
	Data struct {
		Episodes []tvdbEpisode `json:"episodes"`
		Series   struct {
			Episodes []tvdbEpisode `json:"episodes"`
		} `json:"series"`
	} `json:"data"`
	Links struct {
		Next *string `json:"next"`
	} `json:"links"`
}

// episodes: the page's episodes, nested under data.series in the translated
// list.
func (r *tvdbEpisodePage) episodes() []tvdbEpisode {
	if len(r.Data.Episodes) == 0 {
		return r.Data.Series.Episodes
	}
	return r.Data.Episodes
}

type tvdbEpisode struct {
	ID       int    `json:"id"`
	Season   *int   `json:"seasonNumber"`
	Number   *int   `json:"number"`
	Absolute int    `json:"absoluteNumber"`
	Name     string `json:"name"`
	Overview string `json:"overview"`
	Aired    string `json:"aired"`
	Image    string `json:"image"`
	Runtime  int    `json:"runtime"`
}

const episodesTTL = 2 * 24 * time.Hour

func episodesKey(id, page int) string { return fmt.Sprintf("%d/episodes-%d.json", id, page) }

// episodePages reads a paged TheTVDB episode list, at most 50 pages from
// first (v4 counts from 0, v3 from 1). read fetches one page and says whether
// there's another. The first page's error is the list's; past it a 404 just
// ends the list, and other errors leave it incomplete.
func episodePages(id, first int, read func(page int) (more bool, err error)) error {
	for page := first; page < first+50; page++ {
		more, err := read(page)
		switch {
		case err != nil && page == first:
			return err
		case fetch.IsNotFound(err): // past the last page
			return nil
		case err != nil:
			return fmt.Errorf("%w: tvdb %d page %d: %v", ErrIncomplete, id, page, err)
		case !more:
			return nil
		}
	}
	return nil
}
