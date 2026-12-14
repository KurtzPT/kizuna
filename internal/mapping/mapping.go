// Package mapping links AniDB ids to the ids of other sites (TVDB, TMDB,
// IMDb, MyAnimeList, AniList, Kitsu, Anime News Network). Two lists are merged, always in this
// order; the second only fills ids the first lacks:
//
//	animelists  Anime-Lists anime-list-master.xml: TVDB/TMDB/IMDb ids plus
//	            TVDB and TMDB season, episode offset and per-episode exceptions
//	fribb       Fribb/anime-lists anime-list-mini.json: Anime-Lists merged with
//	            anime-offline-database (MAL, AniList, Kitsu, ANN ids) and ids looked
//	            up on TMDB (many extra IMDb/TMDB ids)
//
// The order is fixed: Fribb has an id for nearly every anime, so ahead of
// Anime-Lists it would hide that list's seasons, offsets and per-episode
// exceptions (merge takes a placement only for an id the entry lacks).
//
// An optional anime-list-custom.xml in the data folder (Anime-Lists format)
// always wins, also while no list has loaded yet: its entry replaces the
// lists' entry, except that the MAL, AniList, Kitsu and ANN ids it leaves as
// 0 come from the lists.
package mapping

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"kizuna/internal/fetch"
)

// Lists holds the merged mapping in memory. A load swaps in a whole new
// snapshot; each lookup reads one, so it never mixes two loads.
type Lists struct {
	cur atomic.Pointer[snapshot] // nil until something loaded
}

// snapshot is one loaded mapping. It never changes once stored.
type snapshot struct {
	byAID  map[int]Entry
	byNum  map[string]map[int][]int // source -> numeric id -> aids (sorted)
	byIMDB map[string][]int         // IMDb id -> aids (sorted)
	sum    [32]byte                 // of everything it was loaded from (zero = load in full next time)
	// customOnly: no list has loaded yet; byAID holds anime-list-custom.xml alone.
	customOnly bool
	from       []string      // the lists it was built from
	custom     map[int]Entry // anime-list-custom.xml's entries, as it last parsed
}

// empty answers lookups before anything loaded.
var empty = &snapshot{}

func (l *Lists) get() *snapshot {
	if s := l.cur.Load(); s != nil {
		return s
	}
	return empty
}

// customFile is the user's own corrections, in the data folder.
const customFile = "anime-list-custom.xml"

// listSource is one mapping list: how it is downloaded and parsed.
type listSource struct {
	name  string
	get   func(context.Context, *fetch.Client, func([]byte) error) ([]byte, error)
	parse func([]byte) (map[int]Entry, error)
}

// listSources: the lists, in the order they are merged (the package comment
// says why Anime-Lists is first).
var listSources = []listSource{
	{"animelists", getAnimeLists, parseAnimeLists},
	{"fribb", getFribb, parseFribb},
}

func nonEmpty(parse func([]byte) (map[int]Entry, error)) func([]byte) (map[int]Entry, error) {
	return func(b []byte) (map[int]Entry, error) {
		list, err := parse(b)
		if err == nil && len(list) == 0 {
			err = errors.New("no entries")
		}
		return list, err
	}
}

// Load downloads (daily) both lists and merges them, Anime-Lists first.
// On the first load, a list that fails is skipped as long as another one
// loads. Once the mapping is Ready, a failed list it was built from keeps it
// as loaded (the lists fill each other's gaps, so one alone would lose ids
// and episode exceptions); a failed list it never had doesn't hold back
// changes to the others or to the custom file. When nothing changed since
// the last load (most days: the lists answer 304 and the custom file is the
// same), the loaded mapping is kept as is. A load cancelled while Kizuna
// stops changes nothing.
func (l *Lists) Load(ctx context.Context, f *fetch.Client, dataDir string) error {
	type downloaded struct {
		src   string
		data  []byte
		list  map[int]Entry // already parsed by fetch.Checked; nil = parse data
		parse func([]byte) (map[int]Entry, error)
	}
	var got []downloaded
	var errs []error
	var failed []string
	h := sha256.New()
	for _, ls := range listSources {
		src := ls.name
		c := &fetch.Checked[map[int]Entry]{Parse: nonEmpty(ls.parse)}
		data, err := ls.get(ctx, f, c.Validate)
		if err != nil {
			errs, failed = append(errs, fmt.Errorf("%s: %w", src, err)), append(failed, src)
			continue
		}
		fmt.Fprintf(h, "%s:%d:", src, len(data))
		h.Write(data)
		list, ok := c.Result(data)
		if ok {
			data = nil // parsed already: don't hold on to the download
		}
		got = append(got, downloaded{src, data, list, ls.parse})
	}
	if err := ctx.Err(); err != nil { // stopping: fetch may still answer with cached copies
		return err
	}
	custom, customErr := os.ReadFile(filepath.Join(dataDir, customFile))
	if customErr == nil {
		fmt.Fprintf(h, "custom:%d:", len(custom))
		h.Write(custom)
	} else if !errors.Is(customErr, fs.ErrNotExist) {
		// Unreadable is a change too: it is reported below, not passed
		// over as "unchanged" next to lists that stayed the same.
		fmt.Fprintf(h, "custom-unreadable:%v", customErr)
	}
	var sum [32]byte
	h.Sum(sum[:0])
	if len(got) > 0 && l.loadedFrom(sum) {
		slog.Debug("mapping unchanged; keeping the loaded one", "lists", len(got))
		return errors.Join(errs...)
	}

	var entries map[int]Entry // the first list's own map: this load made it
	var from []string
	for i := range got {
		g := &got[i]
		list := g.list
		if list == nil {
			var err error
			list, err = g.parse(g.data)
			g.data = nil
			if err != nil {
				errs, failed = append(errs, fmt.Errorf("%s: %w", g.src, err)), append(failed, g.src)
				continue
			}
		}
		added, filled := len(list), 0
		if entries == nil {
			entries = list
		} else {
			added, filled = merge(entries, list)
		}
		from = append(from, g.src)
		slog.Info("mapping loaded", "list", g.src, "entries", len(list), "new", added, "filled", filled)
	}
	listsLoaded := len(entries) > 0
	if !listsLoaded {
		errs = append(errs, errors.New("no mapping list loaded"))
	}
	if l.keeps(listsLoaded, failed) { // keep the full mapping of an earlier load (custom entries included)
		return errors.Join(append(errs, errors.New("keeping the mapping loaded earlier"))...)
	}
	if entries == nil {
		entries = map[int]Entry{}
	}
	// A broken custom file is reported but never costs the downloaded lists,
	// nor the custom entries it held the last time it parsed.
	var extra map[int]Entry
	keptEmpty := false
	lastCustom := l.get().custom // the custom entries of the load before
	switch {
	case customErr == nil && len(custom) == 0 && len(lastCustom) > 0:
		// Zero bytes after a load that had entries: most likely an editor
		// that truncates the file before it writes the new version, caught
		// in between. Keep the last load's custom entries; the next load
		// reads the file again. Only exactly zero bytes: blanks, a BOM or
		// a comment were written by someone and still mean no entries.
		// Deleting the file or leaving <anime-list/> turns them off.
		extra, keptEmpty = lastCustom, true
		slog.Warn("mapping: anime-list-custom.xml is empty: still using the entries it had; "+
			"to turn your corrections off, delete the file or leave <anime-list/> in it", "file", customFile, "entries", len(extra))
	case customErr == nil:
		var err error
		switch extra, err = parseAnimeListsFile(custom, customFile); {
		case errors.Is(err, io.EOF):
			// The file ends before any element: blanks, a BOM, only <?xml?>
			// or a comment, or zero bytes with no entries to keep (one just
			// created, or found empty at the first load). That is no entries,
			// not broken XML; a document cut off inside an element is a
			// syntax error instead.
			extra = nil
		case err != nil:
			extra = lastCustom
			errs = append(errs, fmt.Errorf("%s ignored, keeping the %d entries of its last good version (fix it and restart, or wait for the daily reload): %w", customFile, len(extra), err))
		}
	case !errors.Is(customErr, fs.ErrNotExist):
		extra = lastCustom
		errs = append(errs, fmt.Errorf("%s unreadable, keeping the %d entries of its last good version: %w", customFile, len(extra), customErr))
	}
	for aid, e := range extra {
		fillLinks(&e, entries[aid])
		entries[aid] = e
	}
	if extra != nil {
		slog.Info("mapping: custom entries applied", "entries", len(extra))
	}
	if len(entries) == 0 {
		return errors.Join(errs...)
	}
	// Custom entries alone are used until a list loads, but don't make the
	// mapping Ready: /health stays degraded and the lists are retried soon.
	// After a problem, load in full again: its error (or the empty file's
	// warning) is logged until it's gone.
	if len(errs) > 0 || keptEmpty {
		sum = [32]byte{}
	}
	l.set(&snapshot{byAID: entries, sum: sum, customOnly: !listsLoaded, from: from, custom: extra})
	return errors.Join(errs...) // non-nil only to log a list that failed
}

// keeps reports whether a load whose lists failed as given should keep the
// Ready mapping loaded earlier: when no list loaded, or when one that failed
// went into that mapping (without it, the mapping would lose its ids).
func (l *Lists) keeps(listsLoaded bool, failed []string) bool {
	s := l.cur.Load()
	if s == nil || s.customOnly {
		return false
	}
	return !listsLoaded || slices.ContainsFunc(failed, func(src string) bool { return slices.Contains(s.from, src) })
}

// loadedFrom reports whether the current mapping was loaded from inputs
// with this sum.
func (l *Lists) loadedFrom(sum [32]byte) bool {
	s := l.cur.Load()
	return s != nil && sum != [32]byte{} && s.sum == sum
}

// merge adds src's entries to dst: unknown AniDB ids are added, known ones
// only get the ids they lack. So dst's list wins: a placement (season,
// offset, exceptions) comes from src only with an id dst has none for.
// Returns how many were added / filled.
func merge(dst, src map[int]Entry) (added, filled int) {
	for aid, s := range src {
		d, ok := dst[aid]
		if !ok {
			dst[aid] = s
			added++
			continue
		}
		changed := false
		place := func(dp *Placement, sp Placement) { // season, offset and exceptions go with the id
			if dp.ID == 0 && sp.ID > 0 {
				*dp = sp
				changed = true
			}
		}
		if !d.noTVDB {
			place(&d.TVDB, s.TVDB)
		}
		place(&d.TMDB, s.TMDB)
		if fillLinks(&d, s) {
			changed = true
		}
		if d.TMDBMovie == 0 && s.TMDBMovie != 0 {
			d.TMDBMovie = s.TMDBMovie
			changed = true
		}
		if d.IMDB == "" && s.IMDB != "" {
			d.IMDB = s.IMDB
			changed = true
		}
		if changed {
			dst[aid] = d
			filled++
		}
	}
	return added, filled
}

func fillLinks(dst *Entry, src Entry) (changed bool) {
	fill := func(dv *int, sv int) {
		if *dv == 0 && sv != 0 {
			*dv = sv
			changed = true
		}
	}
	fill(&dst.MAL, src.MAL)
	fill(&dst.AniList, src.AniList)
	fill(&dst.Kitsu, src.Kitsu)
	fill(&dst.ANN, src.ANN)
	return changed
}

// set builds s's reverse indexes from s.byAID and swaps it in. s.sum is
// what it was loaded from (zero: load in full next time).
func (l *Lists) set(s *snapshot) {
	s.byNum, s.byIMDB = map[string]map[int][]int{}, map[string][]int{}
	add := func(src string, id, aid int) {
		if id == 0 {
			return
		}
		if s.byNum[src] == nil {
			s.byNum[src] = map[int][]int{}
		}
		s.byNum[src][id] = append(s.byNum[src][id], aid)
	}
	for aid, e := range s.byAID {
		add("tvdb", e.TVDB.ID, aid)
		add("tmdb", e.TMDB.ID, aid)
		add("tmdbmovie", e.TMDBMovie, aid)
		add("mal", e.MAL, aid)
		add("anilist", e.AniList, aid)
		add("kitsu", e.Kitsu, aid)
		add("ann", e.ANN, aid)
		if e.IMDB != "" {
			s.byIMDB[e.IMDB] = append(s.byIMDB[e.IMDB], aid)
		}
	}
	for _, ids := range s.byNum {
		for _, aids := range ids {
			slices.Sort(aids)
		}
	}
	for _, aids := range s.byIMDB {
		slices.Sort(aids)
	}
	l.cur.Store(s)
}

// Ready reports whether a mapping list has been loaded (anime-list-custom.xml
// alone doesn't count).
func (l *Lists) Ready() bool {
	s := l.cur.Load()
	return s != nil && !s.customOnly
}

// Missing returns the lists that no loaded mapping has had yet (both
// before the first load): one that failed at the first start with
// nothing cached, while another loaded. Ready is true then, but the mapping
// lacks that list's ids and episode exceptions, so it is worth retrying soon.
// A list that loaded once stays in the mapping even when a later download
// fails (see Load), so it isn't missing then.
func (l *Lists) Missing() []string {
	from := l.get().from
	var out []string
	for _, ls := range listSources {
		if !slices.Contains(from, ls.name) {
			out = append(out, ls.name)
		}
	}
	return out
}

// SetForTest replaces the mapping (for tests in other packages).
func (l *Lists) SetForTest(entries map[int]Entry) { l.set(&snapshot{byAID: entries}) }

// ByAID returns the entry for an AniDB id (zero Entry when unknown).
func (l *Lists) ByAID(aid int) Entry { return l.get().byAID[aid] }

// AIDsForTVDB returns every AniDB entry mapped to a TVDB series (sorted).
// The slice is the mapping's own (no copy, lookups don't allocate): read it
// only. It is clipped, so appending to it copies instead of writing into the
// mapping.
func (l *Lists) AIDsForTVDB(tvdb int) []int { return slices.Clip(l.get().byNum["tvdb"][tvdb]) }

// FirstAID returns the AniDB entry that starts a TVDB series: season 1 (or
// absolute) with no offset, else the lowest id mapped to it, preferring one
// that isn't special-only. 0 if none.
func (l *Lists) FirstAID(tvdb int) int { return l.get().firstAID("tvdb", tvdb) }

// StartsShow reports whether an AniDB entry is the first one of its series
// on a site ("tvdb" or "tmdb"), picked like FirstAID by the entry's
// placement there.
func (l *Lists) StartsShow(site string, aid int) bool { return l.get().startsShow(site, aid) }

// IMDbIDs returns every IMDb id the merged mapping has (sorted, no repeats):
// what the IMDb index is built for. A new slice each call.
func (l *Lists) IMDbIDs() []string {
	return slices.Sorted(maps.Keys(l.get().byIMDB))
}

// AIDFor returns the AniDB id for another site's id (source: tvdb, tmdb,
// tmdbmovie, imdb, mal, anilist, kitsu, ann; "tmdb" means a TMDB TV show,
// "tmdbmovie" a TMDB movie), or 0. When a series-level id
// (TVDB, TMDB, IMDb) covers several AniDB entries, the series' first entry
// wins: for TVDB and TMDB picked like FirstAID by the entry's placement on
// that site; for the others the entry that starts its series (on TheTVDB,
// or on TheMovieDb when it has no TVDB id), else the lowest one that isn't
// special-only on either.
func (l *Lists) AIDFor(source, id string) int { return l.get().aidFor(source, id) }

// aids returns the AniDB ids mapped to a source id (sorted).
func (s *snapshot) aids(source, id string) []int {
	if source == "imdb" {
		return s.byIMDB[strings.TrimSpace(id)]
	}
	return s.byNum[source][atoi(id)]
}

func (s *snapshot) startsShow(site string, aid int) bool {
	id := s.byAID[aid].on(site).ID
	return id > 0 && s.firstAID(site, id) == aid
}

// firstAID returns the first entry mapped to a site's series whose placement
// starts it, else the lowest one that isn't special-only (a movie or OVA
// among the series' specials, on TheTVDB or on that site), else the lowest
// one (0 if none).
func (s *snapshot) firstAID(site string, id int) int {
	aids := s.byNum[site][id]
	for _, aid := range aids {
		if s.byAID[aid].on(site).starts() {
			return aid
		}
	}
	return s.lowestRegular(aids, site)
}

// lowestRegular returns the lowest of aids that isn't special-only (a movie
// or OVA among the series' specials, on TheTVDB or on site), else the lowest
// one (0 if none).
func (s *snapshot) lowestRegular(aids []int, site string) int {
	for _, aid := range aids {
		if e := s.byAID[aid]; !e.SpecialOnly() && !e.on(site).specialsOnly() {
			return aid
		}
	}
	if len(aids) > 0 {
		return aids[0]
	}
	return 0
}

func (s *snapshot) aidFor(source, id string) int {
	if source == "tvdb" || source == "tmdb" {
		return s.firstAID(source, atoi(id))
	}
	aids := s.aids(source, id)
	for _, aid := range aids {
		if s.startsSeries(aid) {
			return aid
		}
	}
	return s.lowestRegular(aids, "tmdb")
}

// startsSeries: an entry is the first one of its TVDB series, or of its
// TMDB show when there is no TVDB id, for aidFor.
func (s *snapshot) startsSeries(aid int) bool {
	if s.byAID[aid].TVDB.ID > 0 {
		return s.startsShow("tvdb", aid)
	}
	return s.startsShow("tmdb", aid)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// first value of a comma separated list ("123,456" -> "123").
func first(s string) string {
	s, _, _ = strings.Cut(s, ",")
	return strings.TrimSpace(s)
}

// imdbID returns the first IMDb title id ("tt…") of ids, or "": an id of
// another kind, or an empty one, may come before it.
func imdbID(ids ...string) string {
	for _, id := range ids {
		if id = strings.TrimSpace(id); strings.HasPrefix(id, "tt") {
			return id
		}
	}
	return ""
}
