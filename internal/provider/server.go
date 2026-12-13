package provider

import (
	"context"
	"encoding/json"
	"errors"
	"hash/maphash"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"kizuna/internal/fetch"
	"kizuna/internal/report"
)

// Version is set at build time (-ldflags "-X kizuna/internal/provider.Version=1.2.3").
var Version = "dev"

// requestTimeout bounds one Plex request, the wait for the first list load
// included. A slow AniDB download that runs past it keeps going in the
// background and is used on the next refresh.
const requestTimeout = 25 * time.Second

// Handler returns the HTTP routes, behind the ALLOW_FROM / ALLOWED_HOSTS
// check (access.go):
//
//	GET  /health
//	GET  /{mode}                                      provider description
//	POST /{mode}/library/metadata/matches             match
//	GET  /{mode}/library/metadata/{key}               show / season / episode
//	GET  /{mode}/library/metadata/{key}/children      seasons or episodes
//	GET  /{mode}/library/metadata/{key}/grandchildren all episodes of a show
//	GET  /{mode}/library/metadata/{key}/images        artwork
//	GET  /{mode}/library/metadata/{key}/extras        none (Plex asks on every refresh)
func (p *Provider) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", p.health)
	mux.HandleFunc("GET /{mode}", p.withMode(p.describe))
	mux.HandleFunc("POST /{mode}/library/metadata/matches", p.withMode(p.waitLoaded(p.match)))
	mux.HandleFunc("GET /{mode}/library/metadata/{key}", p.withMode(p.waitLoaded(p.metadata)))
	mux.HandleFunc("GET /{mode}/library/metadata/{key}/{sub}", p.withMode(p.waitLoaded(p.metadata)))
	return p.guard(mux)
}

type modeHandler func(w http.ResponseWriter, r *http.Request, mode Mode)

func (p *Provider) withMode(h modeHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mode, ok := Modes[r.PathValue("mode")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		// A mode without its source answers 503 (Plex keeps what it has)
		// with the reason. Its description still answers, so Plex can add
		// the provider before the key is set.
		if why := p.matcher().modeOff(mode); why != "" && r.URL.Path != "/"+mode.Path {
			if p.offLogged.due(mode.Path) {
				slog.Warn("a request for a mode that is off; set its key or use another mode", "mode", "/"+mode.Path, "why", why)
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "/" + mode.Path + " is off: " + why})
			return
		}
		debug := debugOn(r.Context())
		if !debug && p.reports == nil { // nothing reads the status, the size or the time
			h(w, r, mode)
			return
		}
		start := time.Now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		uri := fetch.Redact(r.URL.RequestURI())
		var rq *report.Request // filled in by the handler, for the match report
		if p.reports != nil {
			rq = &report.Request{Time: start, Mode: mode.Path, Method: r.Method, URL: uri}
			r = r.WithContext(report.WithRequest(r.Context(), rq))
		}
		h(rec, r, mode)
		took := time.Since(start)
		if debug {
			args := []any{"method", r.Method, "url", uri, "status", rec.status,
				"bytes", rec.bytes, "took", took.Round(time.Millisecond)}
			pageStart, pageSize := r.Header.Get("X-Plex-Container-Start"), r.Header.Get("X-Plex-Container-Size")
			if pageStart != "" || pageSize != "" { // paging in the query is in the URL already
				args = append(args, "page_start", pageStart, "page_size", pageSize)
			}
			slog.Debug("plex request", args...)
		}
		if rq != nil {
			rq.Status, rq.Bytes, rq.TookMS = rec.status, rec.bytes, float64(took.Microseconds())/1000
			p.reports.AddRequest(*rq)
		}
	}
}

// everyTenMinutes reports a key as due at most once every 10 minutes, so a
// Plex library scan doesn't repeat one warning per show.
type everyTenMinutes struct {
	mu  sync.Mutex
	at  map[string]time.Time
	max int // past this many keys all are forgotten (0 = no limit): an internet scan's addresses can't fill memory
}

// maxDueKey bounds a kept key: a longer one (a match title can be as long as
// the body cap) is kept as its start and a hash, so memory stays bounded.
const maxDueKey = 256

var dueSeed = maphash.MakeSeed()

func (e *everyTenMinutes) due(key string) bool {
	if len(key) > maxDueKey {
		key = key[:maxDueKey-16] + strconv.FormatUint(maphash.String(dueSeed, key), 16)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if t, ok := e.at[key]; ok && time.Since(t) < 10*time.Minute {
		return false
	}
	if e.at == nil || (e.max > 0 && len(e.at) >= e.max) {
		e.at = map[string]time.Time{}
	}
	e.at[key] = time.Now()
	return true
}

// recorder notes the status and size of an answer for the request log and
// the match report (withMode makes one only when either is on).
type recorder struct {
	http.ResponseWriter
	status, bytes int
}

func (r *recorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

// waitLoaded holds a request until the first list load is over: before it,
// nothing matches and shows are built without their ids, and Plex would keep
// what it got. It waits for IMDb's index too (imdb.Store.Ready: built from
// the files on disk, never a download): a show built before it has no IMDb
// score. A wait that outlasts requestTimeout gets a 503 "starting",
// which Plex treats as a failed request, not as an answer; so does one
// waiting when Kizuna stops (Stop), at once. It also starts the request's
// requestTimeout: h gets what the wait left of it.
func (p *Provider) waitLoaded(h modeHandler) modeHandler {
	return func(w http.ResponseWriter, r *http.Request, mode Mode) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		for _, c := range [...]<-chan struct{}{p.loaded, p.imdb.Ready()} {
			select {
			case <-c: // ready: no wait, even while stopping (the drain lets the request finish)
				continue
			default:
			}
			select {
			case <-c:
			case <-p.stopping:
				writeJSON(w, http.StatusServiceUnavailable, healthAnswer{Status: "stopping", Version: Version})
				return
			case <-ctx.Done():
				writeJSON(w, http.StatusServiceUnavailable, healthAnswer{Status: "starting", Version: Version})
				return
			}
		}
		h(w, r.WithContext(ctx), mode)
	}
}

type healthAnswer struct {
	Status  string   `json:"status"` // ok, starting, degraded; stopping (waitLoaded only)
	Missing []string `json:"missing,omitempty"`
	Version string   `json:"version"`
}

// health answers 503 until matching can work: "starting" during the first
// list load and while the title list isn't loaded, "degraded" while the id
// mapping isn't (titles still match, but TVDB tags and /tvdb mode find
// nothing), so Docker marks the container unhealthy instead of hiding a
// half-working provider.
func (p *Provider) health(w http.ResponseWriter, _ *http.Request) {
	loading := true
	select {
	case <-p.loaded:
		loading = false
	default:
	}
	switch {
	case loading || !p.titles.Ready():
		writeJSON(w, http.StatusServiceUnavailable, healthAnswer{Status: "starting", Version: Version})
	case !p.lists.Ready():
		writeJSON(w, http.StatusServiceUnavailable, healthAnswer{Status: "degraded", Missing: []string{"mapping"}, Version: Version})
	default:
		writeJSON(w, http.StatusOK, healthAnswer{Status: "ok", Version: Version})
	}
}

func (p *Provider) describe(w http.ResponseWriter, _ *http.Request, mode Mode) {
	var d MediaProvider
	mp := &d.MediaProvider
	mp.Identifier, mp.Title, mp.Version = mode.Identifier(), mode.Title, Version
	for _, t := range []int{2, 3, 4} {
		mp.Types = append(mp.Types, Type{Type: t, Scheme: []Scheme{{mode.Identifier()}}})
	}
	mp.Feature = []Feature{{"metadata", metadataPath}, {"match", metadataPath + "/matches"}}
	writeJSON(w, http.StatusOK, d)
}

func (p *Provider) match(w http.ResponseWriter, r *http.Request, mode Mode) {
	req, err := readMatch(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	items, err := p.Match(r.Context(), mode, req)
	if err != nil && !noShow(err) {
		writeUnavailable(w, err)
		return
	}
	writeJSON(w, http.StatusOK, container(mode, items, 0, len(items)))
}

// timedOut: the request's own time ran out before the show was ready; its
// build goes on. (A build out of its own time is errBuildTimeout.)
func timedOut(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// writeUnavailable answers a show that couldn't be built, but may exist,
// with a 503, like a request that outwaited the first list load: Plex keeps
// what it has (no "no match", no lost item) and asks again. A show that
// wasn't ready in the request's time is still being built and is cached; a
// build out of its own time is over, and the next request builds again; for
// any other failure the answer names the reason (a source down, a key not
// set).
func writeUnavailable(w http.ResponseWriter, err error) {
	var why string
	switch {
	case errors.Is(err, errBuildTimeout):
		why = "the show's sources didn't answer in time, try again"
	case timedOut(err):
		why = "the show wasn't ready in time; it is still being built, try again"
	default:
		why = "the show can't be built now, try again later: " + err.Error()
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": why})
}

// keyRe is a rating key: a show key (rootPattern), plus a season and an episode.
var keyRe = regexp.MustCompile(`^(` + rootPattern + `)(?:-s(\d+)(?:-e(\d+))?)?$`)

// OnExtrasRequest sets what is called, with the show's GUID, each time Plex
// asks for a show's extras, which it does on every metadata refresh of the
// show. f runs inside the request, so it must not wait. Call this before
// serving.
func (p *Provider) OnExtrasRequest(f func(guid string)) { p.onExtras = f }

func (p *Provider) metadata(w http.ResponseWriter, r *http.Request, mode Mode) {
	m := keyRe.FindStringSubmatch(r.PathValue("key"))
	sub := r.PathValue("sub")
	if m == nil || (sub != "" && sub != "children" && sub != "grandchildren" && sub != "images" && sub != "extras") {
		http.NotFound(w, r)
		return
	}
	if sub == "extras" {
		// Kizuna has no extras of its own. Plex asks for a show's on every
		// refresh, just before it sets the titles of the local opening and
		// ending extras back to their file names: the moment to plan their
		// renaming (PLEX_URL, internal/plex).
		if m[2] == "" && p.onExtras != nil {
			p.onExtras(mode.GUID("show", m[1]))
		}
		writeJSON(w, http.StatusOK, container(mode, nil, 0, 0))
		return
	}
	ctx := r.Context()
	if rq := report.RequestFrom(ctx); rq != nil {
		rq.Key = p.reportKey(m[1])
	}
	s, err := p.show(ctx, m[1])
	if err != nil {
		slog.Debug("metadata: show not available", "key", r.PathValue("key"), "err", err)
		if !noShow(err) {
			writeUnavailable(w, err)
			return
		}
		if rq := report.RequestFrom(ctx); rq != nil && p.noPage(m[1], err) {
			rq.Key = "" // on no page, or every key asked for would leave one
		}
		http.NotFound(w, r)
		return
	}
	withChildren := param(r, "includeChildren") == "1"

	var item *Item
	switch {
	case m[2] == "": // show
		switch sub {
		case "children":
			seasons := s.Seasons()
			writePaged(w, r, mode, len(seasons), func(i int) Item { return *p.seasonItem(mode, s, seasons[i], false) })
			return
		case "grandchildren":
			seasons, total := s.Seasons(), 0
			for _, n := range seasons {
				total += len(s.Episodes[n])
			}
			// writePaged asks for the page's items in order: walk the seasons
			// along with it (si: the season, before: episodes ahead of it).
			si, before := 0, 0
			writePaged(w, r, mode, total, func(i int) Item {
				for i-before >= len(s.Episodes[seasons[si]]) {
					before += len(s.Episodes[seasons[si]])
					si++
				}
				return p.episodeItem(mode, s, &s.Episodes[seasons[si]][i-before])
			})
			return
		}
		it := p.showItem(mode, s, withChildren)
		item = &it
	case m[3] == "": // season
		n, _ := strconv.Atoi(m[2])
		item = p.seasonItem(mode, s, n, withChildren && sub != "children")
		if item != nil && sub == "children" {
			eps := s.Episodes[n]
			writePaged(w, r, mode, len(eps), func(i int) Item { return p.episodeItem(mode, s, &eps[i]) })
			return
		}
	default: // episode
		n, _ := strconv.Atoi(m[2])
		i, _ := strconv.Atoi(m[3])
		if ep := s.Episode(n, i); ep != nil {
			it := p.episodeItem(mode, s, ep)
			item = &it
		}
	}
	if item == nil || sub == "grandchildren" || (sub == "children" && m[3] != "") {
		http.NotFound(w, r)
		return
	}
	if sub == "images" {
		c := container(mode, nil, 0, len(item.Image))
		c.MediaContainer.Image = item.Image
		c.MediaContainer.Size = len(item.Image)
		writeJSON(w, http.StatusOK, c)
		return
	}
	writeJSON(w, http.StatusOK, container(mode, []Item{*item}, 0, 1))
}

func container(mode Mode, items []Item, offset, total int) Container {
	return Container{MediaContainer{Offset: offset, TotalSize: total, Size: len(items),
		Identifier: mode.Identifier(), Metadata: items}}
}

// writePaged applies X-Plex-Container-Start/-Size (header or query) to n
// items and builds only the ones on the page, in order (a long show's
// episodes are asked for 20 at a time). Without them the spec asks for the
// first 20.
func writePaged(w http.ResponseWriter, r *http.Request, mode Mode, n int, item func(i int) Item) {
	start, _ := strconv.Atoi(param(r, "X-Plex-Container-Start"))
	size, err := strconv.Atoi(param(r, "X-Plex-Container-Size"))
	if err != nil || size < 0 {
		size = 20
	}
	start = min(max(start, 0), n)
	end := start + min(size, n-start) // no start+size: a huge size would overflow
	items := make([]Item, 0, end-start)
	for i := start; i < end; i++ {
		items = append(items, item(i))
	}
	w.Header().Set("X-Plex-Container-Start", strconv.Itoa(start))
	w.Header().Set("X-Plex-Container-Total-Size", strconv.Itoa(n))
	writeJSON(w, http.StatusOK, container(mode, items, start, n))
}

// param reads a Plex parameter from the headers or the query string.
func param(r *http.Request, name string) string {
	if v := r.Header.Get(name); v != "" {
		return v
	}
	return r.URL.Query().Get(name)
}

// readMatch accepts JSON or form bodies, with numbers as numbers or strings,
// plus hints in the query string (Plex clients differ).
func readMatch(r *http.Request) (MatchRequest, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return MatchRequest{}, err
	}
	if debugOn(r.Context()) { // the body string only for the log
		slog.Debug("plex match body", "body", string(raw[:min(len(raw), 4096)]))
	}
	fields := map[string]string{}
	if body := strings.TrimSpace(string(raw)); strings.HasPrefix(body, "{") {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return MatchRequest{}, err
		}
		for k, v := range m {
			switch v := v.(type) {
			case string:
				fields[k] = v
			case float64:
				fields[k] = strconv.FormatFloat(v, 'f', -1, 64)
			case bool:
				fields[k] = map[bool]string{true: "1", false: "0"}[v]
			}
		}
	} else {
		form, err := url.ParseQuery(body)
		if err != nil { // a bad "%" or a ";": matching without the body's fields would answer "no match"
			return MatchRequest{}, err
		}
		for k := range form {
			fields[k] = form.Get(k)
		}
	}
	for k, v := range r.URL.Query() { // parsed once: Query() parses on every call
		if _, ok := fields[k]; !ok {
			fields[k] = v[0]
		}
	}
	num := func(k string) *int {
		if n, err := strconv.Atoi(fields[k]); err == nil {
			return &n
		}
		return nil
	}
	req := MatchRequest{Title: fields["title"], ParentTitle: fields["parentTitle"], GrandparentTitle: fields["grandparentTitle"],
		GUID: fields["guid"], Filename: fields["filename"], Index: num("index"), ParentIndex: num("parentIndex")}
	req.Type = deref(num("type"), 2)
	if req.GUID == "" {
		// A season or episode Plex asks for under its show (a file in a
		// season the show's Children lacked) names the show by its GUID.
		switch req.Type {
		case 3:
			req.GUID = fields["parentGuid"]
		case 4:
			req.GUID = fields["grandparentGuid"]
		}
	}
	req.Year = deref(num("year"), 0)
	flag := func(k string) int {
		if fields[k] == "1" || fields[k] == "true" {
			return 1
		}
		return 0
	}
	req.Manual, req.IncludeChildren = flag("manual"), flag("includeChildren")
	return req, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
