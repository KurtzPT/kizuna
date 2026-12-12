package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"kizuna/internal/fetch"
)

// The answers in testdata/plex are trimmed copies of the service's real
// ones (2026-11-13): Frieren (TheTVDB 424536) and Your Name. (TheMovieDb
// movie 372058).
const (
	frierenShow = "631ccdfccbff4464978f9d53"
	frierenS0   = "65281ecb652e2431381cbf47"
	frierenS1   = "631ccdfccbff4464978f9d55"
	yourName    = "5d776bfffb0d55001f579a01"
	plexToken   = "plex-secret-token"
)

// plexNet is Plex's service: it answers from testdata by request, and
// records each request. A match answers by the guid in its body.
type plexNet struct {
	mu      sync.Mutex
	asked   []plexAsked
	answers map[string]string // "GET /library/metadata/<id>[@start]" or "POST tvdb://1" -> "file" or "<code> <body>"
}

type plexAsked struct {
	method, url, body, token, lang, start, size string
}

func (n *plexNet) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	a := plexAsked{r.Method, r.URL.String(), string(body), r.Header.Get("X-Plex-Token"), r.Header.Get("X-Plex-Language"),
		r.Header.Get("X-Plex-Container-Start"), r.Header.Get("X-Plex-Container-Size")}
	n.mu.Lock()
	n.asked = append(n.asked, a)
	n.mu.Unlock()
	key := r.Method + " " + r.URL.Path
	if r.Method == http.MethodPost {
		var m struct {
			Type int    `json:"type"`
			GUID string `json:"guid"`
		}
		_ = json.Unmarshal(body, &m)
		key = fmt.Sprintf("POST %d %s", m.Type, m.GUID)
	}
	if a.start != "" && a.start != "0" {
		key += "@" + a.start
	}
	code, out := http.StatusNotFound, `{"Error":{"statusCode":404}}`
	if v, ok := n.answers[key]; ok {
		if c, rest, ok := strings.Cut(v, " "); ok && len(c) == 3 {
			code, _ = strconv.Atoi(c)
			out = rest
		} else {
			data, err := os.ReadFile(filepath.Join("testdata", "plex", v))
			if err != nil {
				return nil, err
			}
			code, out = http.StatusOK, string(data)
		}
	}
	h := http.Header{}
	if code/100 == 3 {
		h.Set("Location", "https://elsewhere.example/x")
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(out)), Header: h, Request: r}, nil
}

func (n *plexNet) requests() []plexAsked {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.asked)
}

func (n *plexNet) count(method, path string) int {
	c := 0
	for _, a := range n.requests() {
		if a.method == method && strings.HasSuffix(strings.SplitN(a.url, "?", 2)[0], path) {
			c++
		}
	}
	return c
}

// frieren is the service with Frieren and Your Name. in it.
func frieren() map[string]string {
	return map[string]string{
		"POST 2 tvdb://424536":                               "match-frieren.json",
		"POST 1 tmdb://372058":                               "match-yourname.json",
		"POST 1 imdb://tt5311514":                            "match-yourname.json",
		"GET /library/metadata/" + frierenShow:               "show-frieren.json",
		"GET /library/metadata/" + frierenShow + "/children": "children-frieren.json",
		"GET /library/metadata/" + frierenShow + "/images":   "images-frieren.json",
		"GET /library/metadata/" + frierenS1 + "/children":   "season-frieren-1.json",
		"GET /library/metadata/" + frierenS0 + "/children":   "season-frieren-0.json",
		"GET /library/metadata/" + yourName:                  "movie-yourname.json",
	}
}

func newPlexTest(t *testing.T, answers map[string]string) (*Plex, *plexNet, string) {
	t.Helper()
	dir := t.TempDir()
	f := fetch.New(dir)
	n := &plexNet{answers: answers}
	f.SetTransport(n)
	p := NewPlex(f, plexToken)
	f.ThrottleAll(0)
	return p, n, dir
}

// A series is found by its TheTVDB id, as a series (type 2), and one
// request and one cached file give its title, summary, details and pictures.
func TestPlexShow(t *testing.T) {
	p, n, _ := newPlexTest(t, frieren())
	ctx := context.Background()
	s, err := p.Show(ctx, PlexSeries(424536))
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "Frieren: Beyond Journey's End" || !strings.HasPrefix(s.Summary, "Elf mage Frieren") {
		t.Errorf("title %q summary %q", s.Title, s.Summary)
	}
	d := s.Details
	if len(d.Genres) < 3 || strings.Join(d.Genres[:3], ",") != "Drama,Animation,Adventure" {
		t.Errorf("genres %q", d.Genres)
	}
	if d.Studio != "Madhouse" || d.Date != "2023-09-29" || d.Ratings["US"] != "TV-14" {
		t.Errorf("studio %q date %q ratings %v", d.Studio, d.Date, d.Ratings)
	}
	if len(d.Cast) != 3 || d.Cast[0] != (Person{"Atsumi Tanezaki", "Frieren (voice)",
		"https://metadata-static.plex.tv/b/people/ba0810651155042dcb736b1cdb079d04.jpg"}) {
		t.Errorf("cast %+v", d.Cast)
	}
	if len(d.Directors) == 0 || d.Directors[0] != "Keiichiro Saito" || len(d.Writers) == 0 {
		t.Errorf("directors %q writers %q", d.Directors, d.Writers)
	}
	a := s.Art
	if strings.Join(a.Posters, " ") != "https://image.tmdb.org/t/p/original/dqZENchTd7lp5zht7BdlqM7RBhD.jpg" ||
		strings.Join(a.Backgrounds, " ") != "https://image.tmdb.org/t/p/original/rBOnrVlck7BIlGeWVlzYiZeg4l2.jpg" ||
		strings.Join(a.Logos, " ") != "https://metadata-static.plex.tv/1/009125463f/1a7237f40d55bb1a1db490f7b31ab36e.png" {
		t.Errorf("art %+v", a)
	}
	if _, err := p.Show(ctx, PlexSeries(424536)); err != nil {
		t.Fatal(err)
	}
	if c := n.count("POST", "/library/metadata/matches"); c != 1 {
		t.Errorf("matched %d times, want 1 (cached)", c)
	}
	if c := n.count("GET", "/library/metadata/"+frierenShow); c != 1 {
		t.Errorf("show read %d times, want 1 (cached)", c)
	}
	if body := n.requests()[0].body; body != `{"type":2,"title":"x","guid":"tvdb://424536"}` {
		t.Errorf("match body %s", body)
	}
}

// A movie is asked for as a movie (type 1): by its TheMovieDb movie id, or
// by its IMDb id. Nothing else becomes a request.
func TestPlexMovie(t *testing.T) {
	p, n, _ := newPlexTest(t, frieren())
	ctx := context.Background()
	for _, r := range []PlexRef{PlexMovie(372058), PlexIMDbMovie("tt5311514")} {
		s, err := p.Show(ctx, r)
		if err != nil || s.Title != "Your Name." || s.Details.Ratings["US"] != "PG" || len(s.Art.Posters) != 1 {
			t.Errorf("%s: %+v %v", r, s, err)
		}
	}
	for i, a := range n.requests() {
		if a.method == "POST" && !strings.HasPrefix(a.body, `{"type":1,`) {
			t.Errorf("request %d: %s, want a movie match", i, a.body)
		}
	}
	for _, r := range []PlexRef{PlexMovie(0), PlexIMDbMovie(""), PlexIMDbMovie("../x"), PlexSeries(0)} {
		if s, err := p.Show(ctx, r); err != nil || s.Title != "" {
			t.Errorf("%q: %+v %v, want nothing", r, s, err)
		}
	}
	if s, err := p.Seasons(ctx, PlexMovie(372058)); err != nil || len(s) != 0 {
		t.Errorf("a movie's seasons: %+v %v, want none", s, err)
	}
	if c := len(n.requests()); c != 3 {
		t.Errorf("%d requests, want 3 (two matches, the movie read once)", c)
	}
}

// An empty match means "no Plex show": nothing, no error. It is asked
// again once a day old, not before; a show found is kept 30 days.
func TestPlexNoMatch(t *testing.T) {
	answers := frieren()
	answers["POST 2 tvdb://1"] = "match-none.json"
	p, n, dir := newPlexTest(t, answers)
	ctx := context.Background()
	if s, err := p.Show(ctx, PlexSeries(1)); err != nil || s.Title != "" {
		t.Fatalf("%+v %v, want nothing", s, err)
	}
	if _, err := p.Show(ctx, PlexSeries(1)); err != nil {
		t.Fatal(err)
	}
	if c := n.count("POST", "/matches"); c != 1 {
		t.Fatalf("asked %d times, want 1 (cached for a day)", c)
	}
	age := func(name string, d time.Duration) {
		at := time.Now().Add(-d)
		if err := os.Chtimes(filepath.Join(dir, "plex", name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	age("match-show-tvdb-1.json", 25*time.Hour)
	if _, err := p.Show(ctx, PlexSeries(1)); err != nil {
		t.Fatal(err)
	}
	if c := n.count("POST", "/matches"); c != 2 {
		t.Errorf("asked %d times, want 2 (a day old: asked again)", c)
	}
	if _, err := p.Show(ctx, PlexSeries(424536)); err != nil {
		t.Fatal(err)
	}
	age("match-show-tvdb-424536.json", 25*time.Hour)
	if _, err := p.Show(ctx, PlexSeries(424536)); err != nil {
		t.Fatal(err)
	}
	if c := n.count("POST", "/matches"); c != 3 {
		t.Errorf("asked %d times, want 3 (a show found is kept 30 days)", c)
	}
}

// The token goes on every request, as a header, in English; never in a URL,
// a log line (debug included) or a cache file.
func TestPlexTokenOnlyAsHeader(t *testing.T) {
	logs := &logBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	answers := frieren()
	answers["POST 2 tvdb://7"] = "500 {}" // a failure is logged too
	p, n, dir := newPlexTest(t, answers)
	ctx := context.Background()
	if _, err := p.Show(ctx, PlexSeries(424536)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Episodes(ctx, PlexSeries(424536)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Images(ctx, PlexSeries(424536)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Show(ctx, PlexSeries(7)); err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(logs.String(), "level=DEBUG") || strings.Contains(logs.String(), plexToken) {
		t.Errorf("logs (debug on) hold the token, or nothing was logged:\n%s", logs)
	}
	for _, a := range n.requests() {
		if a.token != plexToken || a.lang != "en-US" {
			t.Errorf("%s %s: token %q language %q", a.method, a.url, a.token, a.lang)
		}
		if !strings.HasPrefix(a.url, "https://metadata.provider.plex.tv/") || strings.Contains(a.url, plexToken) {
			t.Errorf("url %s", a.url)
		}
	}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.Contains(path, plexToken) {
			t.Errorf("cache file name %s has the token", path)
		}
		data, err := os.ReadFile(path)
		if strings.Contains(string(data), plexToken) {
			t.Errorf("cache file %s has the token", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A 401 is a rejected token: one error naming PLEX_TOKEN, and nothing is
// asked until the pause ends. A 403 (Cloudflare's) or a 429 is an ordinary
// failed request that doesn't blame the token.
func TestPlexRejectedToken(t *testing.T) {
	for _, code := range []int{401, 403, 429} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			logs := captureLogs(t)
			answers := frieren()
			answers["POST 2 tvdb://424536"] = strconv.Itoa(code) + ` {"Error":{"message":"You must provide a token!"}}`
			answers["POST 2 tvdb://2"] = "match-frieren.json" // matches, but its read fails too
			answers["GET /library/metadata/"+frierenShow] = strconv.Itoa(code) + ` {}`
			p, n, _ := newPlexTest(t, answers)
			ctx := context.Background()
			for range 2 {
				if _, err := p.Show(ctx, PlexSeries(424536)); err == nil {
					t.Error("no error")
				}
				if _, err := p.Show(ctx, PlexSeries(2)); err == nil {
					t.Error("read: no error")
				}
			}
			named := strings.Count(logs.String(), "PLEX_TOKEN")
			sent := len(n.requests())
			if code == 401 && (named != 1 || sent != 1) {
				t.Errorf("%d lines name PLEX_TOKEN, %d requests: want 1 and 1\n%s", named, sent, logs)
			}
			// Each call asks again: the failed match twice, the other match
			// once (then cached) and its failed read twice.
			if code != 401 && (named != 0 || sent != 5) {
				t.Errorf("%d lines name PLEX_TOKEN, %d requests: want 0 and 5\n%s", named, sent, logs)
			}
			if code != 401 && strings.Contains(logs.String(), "API key") {
				t.Errorf("a %d is logged as a rejected key (fetch's line, which keyCheck's requests leave out)\n%s", code, logs)
			}
		})
	}
}

// A 401 on a read (the match was fine) is a rejected token too: one line
// naming PLEX_TOKEN, and the next calls send nothing.
func TestPlexRejectedTokenOnRead(t *testing.T) {
	logs := captureLogs(t)
	answers := frieren()
	answers["GET /library/metadata/"+frierenShow] = `401 {"Error":{"message":"You must provide a token!"}}`
	p, n, _ := newPlexTest(t, answers)
	ctx := context.Background()
	for range 2 {
		if _, err := p.Show(ctx, PlexSeries(424536)); err == nil {
			t.Error("no error")
		}
	}
	if _, err := p.Show(ctx, PlexMovie(372058)); err == nil {
		t.Error("movie: no error")
	}
	if named, sent := strings.Count(logs.String(), "PLEX_TOKEN"), len(n.requests()); named != 1 || sent != 2 {
		t.Errorf("%d lines name PLEX_TOKEN, %d requests: want 1 and 2 (the match, the read)\n%s", named, sent, logs)
	}
}

// Without a totalSize, a full page means there may be more: the next page
// is read too, until a short one.
func TestPlexPagesWithoutTotal(t *testing.T) {
	page := func(start, n int) string {
		var items []string
		for i := start; i < start+n; i++ {
			items = append(items, fmt.Sprintf(`{"index":%d,"title":"E%d"}`, i, i))
		}
		return `200 {"MediaContainer":{"Metadata":[` + strings.Join(items, ",") + `]}}`
	}
	answers := frieren()
	answers["GET /library/metadata/"+frierenS1+"/children"] = page(1, 200)
	answers["GET /library/metadata/"+frierenS1+"/children@200"] = page(201, 5)
	p, _, _ := newPlexTest(t, answers)
	eps, err := p.Episodes(context.Background(), PlexSeries(424536))
	if err != nil || len(eps) != 205+3 {
		t.Errorf("%d episodes, err %v; want 205 in season 1, 3 specials", len(eps), err)
	}
}

// No request to Plex's service follows a redirect: the token would go along.
func TestPlexNoRedirect(t *testing.T) {
	answers := frieren()
	answers["POST 2 tvdb://424536"] = "302 "
	answers["POST 2 tvdb://2"] = "match-frieren.json" // matches: its reads are redirected
	for _, path := range []string{"", "/children", "/images"} {
		answers["GET /library/metadata/"+frierenShow+path] = "302 "
	}
	p, n, _ := newPlexTest(t, answers)
	ctx := context.Background()
	if _, err := p.Show(ctx, PlexSeries(424536)); err == nil {
		t.Error("match: no error")
	}
	if _, err := p.Show(ctx, PlexSeries(2)); err == nil {
		t.Error("show: no error")
	}
	if _, err := p.Episodes(ctx, PlexSeries(2)); err == nil {
		t.Error("seasons: no error")
	}
	if _, err := p.Images(ctx, PlexSeries(2)); err == nil {
		t.Error("images: no error")
	}
	if got := len(n.requests()); got != 5 {
		t.Errorf("%d requests, want 5", got)
	}
	for _, a := range n.requests() {
		if !strings.HasPrefix(a.url, plexAPI) {
			t.Errorf("followed to %s", a.url)
		}
	}
}

// Seasons come from one season list asked for 200 at once; each season's
// episodes from its own /children, 200 a page, a next page only when there
// are more.
func TestPlexSeasonsAndEpisodes(t *testing.T) {
	answers := frieren()
	// Season 1 with 250 episodes: two pages.
	long := func(start, n int) string {
		var items []string
		for i := start; i < start+n; i++ {
			items = append(items, fmt.Sprintf(`{"index":%d,"parentIndex":1,"title":"E%d","duration":1440000,
				"Director":[{"tag":"D"}],"Writer":[{"tag":" W "},{"tag":"W"}]}`, i, i))
		}
		return fmt.Sprintf(`200 {"MediaContainer":{"offset":%d,"size":%d,"totalSize":250,"Metadata":[%s]}}`, start-1, n, strings.Join(items, ","))
	}
	answers["GET /library/metadata/"+frierenS1+"/children"] = long(1, 200)
	answers["GET /library/metadata/"+frierenS1+"/children@200"] = long(201, 50)
	p, n, _ := newPlexTest(t, answers)
	ctx := context.Background()
	seasons, err := p.Seasons(ctx, PlexSeries(424536))
	if err != nil || len(seasons) != 2 || seasons[0].Number != 0 || seasons[1].Number != 1 || len(seasons[1].Art.Posters) != 1 {
		t.Fatalf("seasons %+v %v", seasons, err)
	}
	eps, err := p.Episodes(ctx, PlexSeries(424536))
	if err != nil {
		t.Fatal(err)
	}
	// Specials last, like TheTVDB's list.
	if len(eps) != 253 || eps[0].Season != 1 || eps[0].Number != 1 || eps[249].Number != 250 || eps[250].Season != 0 {
		t.Fatalf("%d episodes, first %+v", len(eps), eps[0])
	}
	if e := eps[0]; e.Minutes != 24 || strings.Join(e.Directors, ",") != "D" || strings.Join(e.Writers, ",") != "W" || e.ID != 0 {
		t.Errorf("episode %+v", e)
	}
	if e := eps[250]; e.Title != "OO Magic Episode 1: The Magic of Saying What You Are Thinking" || e.Thumb == "" {
		t.Errorf("special %+v", e)
	}
	if c := n.count("GET", frierenShow+"/children"); c != 1 {
		t.Errorf("season list asked %d times, want 1 (cached for both)", c)
	}
	for _, a := range n.requests() {
		if strings.Contains(a.url, "/children") && a.size != "200" {
			t.Errorf("%s asked for %q at once, want 200", a.url, a.size)
		}
	}
	if c := n.count("GET", frierenS1+"/children"); c != 2 {
		t.Errorf("season 1 asked %d times, want 2 pages", c)
	}
}

// An empty page before the totalSize Plex gave is a list cut short: the
// list is incomplete, not silently shorter.
func TestPlexEpisodesCutShort(t *testing.T) {
	answers := frieren()
	answers["GET /library/metadata/"+frierenS1+"/children"] = `200 {"MediaContainer":{"totalSize":300,"Metadata":[{"index":1,"title":"E1"}]}}`
	answers["GET /library/metadata/"+frierenS1+"/children@1"] = `200 {"MediaContainer":{"totalSize":300,"Metadata":[]}}`
	p, _, _ := newPlexTest(t, answers)
	eps, err := p.Episodes(context.Background(), PlexSeries(424536))
	if !errors.Is(err, ErrIncomplete) || len(eps) != 1+3 {
		t.Errorf("%d episodes, err %v; want 4 and incomplete", len(eps), err)
	}
}

// A page that shows the list was cut short isn't cached: the next call asks
// Plex for it again, and gets the whole list once Plex sends it. Cached, it
// would answer for 2 days and the list would stay incomplete.
func TestPlexCutShortPageNotCached(t *testing.T) {
	s1 := "GET /library/metadata/" + frierenS1 + "/children"
	answers := frieren()
	answers[s1] = `200 {"MediaContainer":{"totalSize":3,"Metadata":[{"index":1,"title":"E1"}]}}`
	answers[s1+"@1"] = `200 {"MediaContainer":{"totalSize":3,"Metadata":[]}}`
	p, n, dir := newPlexTest(t, answers)
	ctx := context.Background()
	eps, err := p.Episodes(ctx, PlexSeries(424536))
	if !errors.Is(err, ErrIncomplete) || len(eps) != 1+3 {
		t.Fatalf("%d episodes, err %v; want 4 and incomplete", len(eps), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plex", "children-"+frierenS1+"-1.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the cut-short page is in the cache (stat: %v)", err)
	}
	// Plex is whole again.
	answers[s1+"@1"] = `200 {"MediaContainer":{"totalSize":3,"Metadata":[{"index":2,"title":"E2"},{"index":3,"title":"E3"}]}}`
	eps, err = p.Episodes(ctx, PlexSeries(424536))
	if err != nil || len(eps) != 3+3 || eps[2].Title != "E3" {
		t.Errorf("%d episodes, err %v; want all 6 and no error", len(eps), err)
	}
	if c := n.count("GET", frierenS1+"/children"); c != 3 {
		t.Errorf("season 1 asked %d times, want 3: its first page once, its second page again", c)
	}
	// The whole page is cached like any other.
	if _, err = p.Episodes(ctx, PlexSeries(424536)); err != nil {
		t.Error(err)
	}
	if c := n.count("GET", frierenS1+"/children"); c != 3 {
		t.Errorf("season 1 asked %d times after a whole answer, want still 3", c)
	}
}

// An empty page with nothing after it is an answer like any other, and is
// cached: a season without episodes, and the page after the last full one.
func TestPlexEmptyPageCached(t *testing.T) {
	var items []string
	for i := 1; i <= plexPage; i++ {
		items = append(items, fmt.Sprintf(`{"index":%d,"title":"E%d"}`, i, i))
	}
	answers := frieren()
	answers["GET /library/metadata/"+frierenS0+"/children"] = `200 {"MediaContainer":{"totalSize":0,"Metadata":[]}}`
	answers["GET /library/metadata/"+frierenS1+"/children"] = `200 {"MediaContainer":{"Metadata":[` + strings.Join(items, ",") + `]}}`
	answers["GET /library/metadata/"+frierenS1+"/children@200"] = `200 {"MediaContainer":{"Metadata":[]}}`
	p, n, _ := newPlexTest(t, answers)
	ctx := context.Background()
	for call := 1; call <= 2; call++ {
		eps, err := p.Episodes(ctx, PlexSeries(424536))
		if err != nil || len(eps) != plexPage {
			t.Errorf("call %d: %d episodes, err %v; want %d and no error", call, len(eps), err, plexPage)
		}
		// The match, the season list, season 0's page and season 1's two.
		if got := len(n.requests()); got != 5 {
			t.Errorf("call %d: %d requests so far, want 5 (the second call is all from the cache)", call, got)
		}
	}
}

// A cut-short page is a failed download: when an older copy of that page is
// in the cache, expired, it answers, and the list is the one known before.
func TestPlexCutShortPageOlderCopy(t *testing.T) {
	s1 := "GET /library/metadata/" + frierenS1 + "/children"
	whole := `200 {"MediaContainer":{"totalSize":3,"Metadata":[{"index":2,"title":"E2"},{"index":3,"title":"E3"}]}}`
	answers := frieren()
	answers[s1] = `200 {"MediaContainer":{"totalSize":3,"Metadata":[{"index":1,"title":"E1"}]}}`
	answers[s1+"@1"] = whole
	p, n, dir := newPlexTest(t, answers)
	ctx := context.Background()
	if eps, err := p.Episodes(ctx, PlexSeries(424536)); err != nil || len(eps) != 3+3 {
		t.Fatalf("%d episodes, err %v", len(eps), err)
	}
	// The second page's copy expires, and Plex now cuts the list short.
	file := filepath.Join(dir, "plex", "children-"+frierenS1+"-1.json")
	old := time.Now().Add(-3 * 24 * time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	answers[s1+"@1"] = `200 {"MediaContainer":{"totalSize":3,"Metadata":[]}}`
	eps, err := p.Episodes(ctx, PlexSeries(424536))
	if err != nil || len(eps) != 3+3 || eps[2].Title != "E3" {
		t.Errorf("%d episodes, err %v; want the 6 of the older copy and no error", len(eps), err)
	}
	if c := n.count("GET", frierenS1+"/children"); c != 3 {
		t.Errorf("season 1 asked %d times, want 3: the expired page was asked for again", c)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != strings.TrimPrefix(whole, "200 ") {
		t.Errorf("the older copy was replaced: %s (%v)", data, err)
	}
}

// Keys are matched exactly: one that differs from a key Kizuna reads only in
// case, known or new, is left out, whatever it holds.
func TestPlexKeysMatchedExactly(t *testing.T) {
	answers := frieren()
	answers["GET /library/metadata/"+frierenShow] = `200 {"MediaContainer":{"TotalSize":"x","metadata":7,"Metadata":[{
		"title":"Frieren","Title":[{"tag":"x"}],"SUMMARY":{},"studio":"Madhouse","Studio":[{"tag":"y"}],"Index":"one",
		"Genre":[{"tag":"Fantasy","Tag":[1]}],"genre":"x",
		"Role":[{"tag":"A","Role":{},"role":"B","Order":"x"}],"Image":[{"type":"coverPoster","Type":1,"url":"https://x/p.jpg","URL":[]}]}]}}`
	p, _, _ := newPlexTest(t, answers)
	s, err := p.Show(context.Background(), PlexSeries(424536))
	if err != nil {
		t.Fatal(err)
	}
	d := s.Details
	if s.Title != "Frieren" || d.Studio != "Madhouse" || !slices.Equal(d.Genres, []string{"Fantasy"}) ||
		len(d.Cast) != 1 || d.Cast[0].Role != "B" || !slices.Equal(s.Art.Posters, []string{"https://x/p.jpg"}) {
		t.Errorf("title %q studio %q genres %v cast %v posters %v", s.Title, d.Studio, d.Genres, d.Cast, s.Art.Posters)
	}
}

// A key Kizuna reads that holds another kind of value still fails the
// answer: it isn't dropped silently.
func TestPlexWrongKindFails(t *testing.T) {
	answers := frieren()
	answers["GET /library/metadata/"+frierenShow] = `200 {"MediaContainer":{"Metadata":[{"title":"Frieren","index":"one"}]}}`
	p, _, _ := newPlexTest(t, answers)
	if _, err := p.Show(context.Background(), PlexSeries(424536)); err == nil {
		t.Error("no error")
	}
}

// A season list with more seasons than came in its one page is incomplete:
// the seasons that came, and their episodes, are still given.
func TestPlexSeasonListCutShort(t *testing.T) {
	answers := frieren()
	answers["GET /library/metadata/"+frierenShow+"/children"] = `200 {"MediaContainer":{"totalSize":201,"Metadata":[
		{"ratingKey":"` + frierenS1 + `","index":1,"summary":"S1"}]}}`
	p, _, _ := newPlexTest(t, answers)
	ctx := context.Background()
	seasons, err := p.Seasons(ctx, PlexSeries(424536))
	if !errors.Is(err, ErrIncomplete) || len(seasons) != 1 || seasons[0].Summary != "S1" {
		t.Errorf("seasons %v, err %v; want season 1 and incomplete", seasons, err)
	}
	eps, err := p.Episodes(ctx, PlexSeries(424536))
	if !errors.Is(err, ErrIncomplete) || len(eps) != 3 {
		t.Errorf("%d episodes, err %v; want season 1's 3 and incomplete", len(eps), err)
	}
}

// A season that fails leaves the list incomplete: the others still come.
func TestPlexEpisodesIncomplete(t *testing.T) {
	answers := frieren()
	answers["GET /library/metadata/"+frierenS0+"/children"] = "503 {}"
	p, _, _ := newPlexTest(t, answers)
	eps, err := p.Episodes(context.Background(), PlexSeries(424536))
	if !errors.Is(err, ErrIncomplete) || len(eps) != 3 {
		t.Errorf("%d episodes, err %v", len(eps), err)
	}
}

// The cast is cut to 50, in Plex's order; a rating with a country is kept
// under that country.
func TestPlexDetails(t *testing.T) {
	var roles []plexRole
	for i := 60; i > 0; i-- {
		roles = append(roles, plexRole{Tag: fmt.Sprintf("Actor %d", i), Order: i})
	}
	d, _ := plexItem{Role: roles, ContentRating: "de/16"}.details()
	if len(d.Cast) != 50 || d.Cast[0].Name != "Actor 1" || d.Cast[49].Name != "Actor 50" {
		t.Errorf("%d cast, first %+v", len(d.Cast), d.Cast[0])
	}
	if d.Ratings["DE"] != "16" || len(d.Ratings) != 1 || d.Rating([]string{"DE"}) != "de/16" {
		t.Errorf("ratings %v", d.Ratings)
	}
}

// PlexShow's people are every role Plex lists, past the 50 the cast keeps,
// in Plex's order; the cast is still cut to 50, and an append to it leaves
// the people alone.
func TestPlexShowPeople(t *testing.T) {
	var roles []string
	for i := 60; i > 0; i-- {
		roles = append(roles, fmt.Sprintf(`{"tag":"Actor %d","thumb":"https://plex/%d.jpg","order":%d}`, i, i, i))
	}
	roles = append(roles, `{"tag":" ","order":0}`) // no name: in neither list
	answers := frieren()
	answers["GET /library/metadata/"+frierenShow] = `200 {"MediaContainer":{"Metadata":[{"title":"Frieren","Role":[` +
		strings.Join(roles, ",") + `]}]}}`
	p, _, _ := newPlexTest(t, answers)
	s, err := p.Show(context.Background(), PlexSeries(424536))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.People) != 60 || s.People[0].Name != "Actor 1" || s.People[59] != (Person{"Actor 60", "", "https://plex/60.jpg"}) {
		t.Errorf("%d people, first %+v, last %+v", len(s.People), s.People[0], s.People[len(s.People)-1])
	}
	if len(s.Details.Cast) != 50 || s.Details.Cast[49].Name != "Actor 50" {
		t.Errorf("%d cast, want 50", len(s.Details.Cast))
	}
	grown := append(s.Details.Cast, Person{Name: "Added"})
	if len(grown) != 51 || s.People[50].Name != "Actor 51" {
		t.Errorf("an append to the cast changed the people: %+v", s.People[50])
	}
}

// /images gives each picture with its site.
func TestPlexImages(t *testing.T) {
	p, _, _ := newPlexTest(t, frieren())
	im, err := p.Images(context.Background(), PlexSeries(424536))
	if err != nil {
		t.Fatal(err)
	}
	var src []string
	for _, x := range append(im.Posters, im.Backgrounds...) {
		src = append(src, x.Source)
	}
	if strings.Join(src, ",") != "tmdb,tmdb,imdb,tvdb,tmdb,tvdb,fanarttv" {
		t.Errorf("sources %v", src)
	}
	if im.Backgrounds[2].URL != "https://assets.fanart.tv/fanart/frieren-beyond-journeys-end-651b2c7b0eecb.jpg" {
		t.Errorf("backgrounds %+v", im.Backgrounds)
	}
}

// Without a token nothing is asked.
func TestPlexOff(t *testing.T) {
	f := fetch.New(t.TempDir())
	n := &plexNet{}
	f.SetTransport(n)
	p := NewPlex(f, "")
	if p.Enabled() || (*Plex)(nil).Enabled() {
		t.Error("enabled without a token")
	}
	if _, err := p.Show(context.Background(), PlexSeries(1)); err == nil || len(n.requests()) != 0 {
		t.Errorf("err %v, %d requests", err, len(n.requests()))
	}
}

// An episode's crew: its Director, Writer and Producer tags, producers as
// they come with a repeat once and at most 5, and every one of them with a
// thumb as a photo. A show's crew photos come from the same tags. The
// lower-case "producer" key is another field, not the list.
func TestPlexEpisodeCrewAndPhotos(t *testing.T) {
	var it plexItem
	if err := json.Unmarshal([]byte(`{"index":1,"producer":"x",
		"Director":[{"tag":"D","thumb":"https://plex/d.jpg"}],
		"Writer":[{"tag":" W ","thumb":"https://plex/w.jpg"},{"tag":"W"},{"tag":" ","thumb":"https://plex/none.jpg"}],
		"Producer":[{"tag":"P1","thumb":"https://plex/p1.jpg"},{"tag":"P2"},{"tag":"P1"},{"tag":"P3"},{"tag":"P4"},
			{"tag":"P5"},{"tag":"P6","thumb":"https://plex/p6.jpg"}],
		"Role":[{"tag":"Actor","thumb":"https://plex/actor.jpg"}]}`), &it); err != nil {
		t.Fatal(err)
	}
	e := it.episode(1)
	if strings.Join(e.Directors, ",") != "D" || strings.Join(e.Writers, ",") != "W" || strings.Join(e.Producers, ",") != "P1,P2,P3,P4,P5" {
		t.Errorf("directors %q writers %q producers %q", e.Directors, e.Writers, e.Producers)
	}
	// P6, past the five producers kept, still has a photo: it names a person.
	want := []Person{{Name: "D", Photo: "https://plex/d.jpg"}, {Name: "W", Photo: "https://plex/w.jpg"},
		{Name: "P1", Photo: "https://plex/p1.jpg"}, {Name: "P6", Photo: "https://plex/p6.jpg"}}
	if !slices.Equal(e.Photos, want) {
		t.Errorf("photos %+v\nwant   %+v", e.Photos, want)
	}
	if d, _ := it.details(); !slices.Equal(d.CrewPhotos, want) || strings.Join(d.Directors, ",") != "D" {
		t.Errorf("show crew photos %+v directors %q", d.CrewPhotos, d.Directors)
	}
}

// An empty season list whose totalSize says there are seasons is a list cut
// short, like an episode page: it isn't cached, so the next call asks Plex
// again and gets the seasons once Plex sends them. Cached, it would answer
// every rebuild for 2 days and the show would stay incomplete. An older copy
// of the list, expired, answers instead and is kept.
func TestPlexEmptySeasonListNotCached(t *testing.T) {
	list := "GET /library/metadata/" + frierenShow + "/children"
	answers := frieren()
	answers[list] = `200 {"MediaContainer":{"totalSize":2,"Metadata":[]}}`
	p, n, dir := newPlexTest(t, answers)
	ctx := context.Background()
	if seasons, err := p.Seasons(ctx, PlexSeries(424536)); err == nil || len(seasons) != 0 {
		t.Fatalf("seasons %v, err %v; want none and an error", seasons, err)
	}
	file := filepath.Join(dir, "plex", "children-"+frierenShow+".json")
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the empty season list is in the cache (stat: %v)", err)
	}
	// Plex is whole again: the next call asks, and the list is cached.
	answers[list] = "children-frieren.json"
	for call := 1; call <= 2; call++ {
		if seasons, err := p.Seasons(ctx, PlexSeries(424536)); err != nil || len(seasons) != 2 {
			t.Fatalf("call %d: seasons %v, err %v; want both and no error", call, seasons, err)
		}
	}
	if c := n.count("GET", frierenShow+"/children"); c != 2 {
		t.Errorf("season list asked %d times, want 2: again after the empty one, then from the cache", c)
	}
	// The copy expires, and Plex cuts the list short again: the copy answers.
	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-3 * 24 * time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	answers[list] = `200 {"MediaContainer":{"totalSize":2,"Metadata":[]}}`
	if seasons, err := p.Seasons(ctx, PlexSeries(424536)); err != nil || len(seasons) != 2 {
		t.Errorf("seasons %v, err %v; want the older copy's two and no error", seasons, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != string(whole) {
		t.Errorf("the older copy was replaced: %s (%v)", data, err)
	}
}

// An empty match is asked again only when the cache answered with a copy
// between a day and 30 days old. One just downloaded isn't asked for twice
// (one request, one trace row), nor is one 30 days old or more that
// answered stale for a failed request (one request while Plex is down).
func TestPlexMatchNoneAskedOnce(t *testing.T) {
	match := "POST 2 tvdb://1"
	answers := frieren()
	answers[match] = "match-none.json"
	p, n, dir := newPlexTest(t, answers)
	var mu sync.Mutex
	var rows []fetch.Kind
	ctx := fetch.WithObserver(context.Background(), func(e fetch.Event) {
		if strings.HasSuffix(e.Key, "match-show-tvdb-1.json") {
			mu.Lock()
			rows = append(rows, e.Kind)
			mu.Unlock()
		}
	})
	if id, err := p.match(ctx, PlexSeries(1)); id != "" || err != nil {
		t.Fatalf("%q %v, want nothing and no error", id, err)
	}
	if c := n.count("POST", "/matches"); c != 1 || len(rows) != 1 || rows[0] != fetch.KindNet {
		t.Fatalf("no copy: %d requests, trace %v; want one request and one net row", c, rows)
	}
	at := time.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "plex", "match-show-tvdb-1.json"), at, at); err != nil {
		t.Fatal(err)
	}
	answers[match] = "503 {}"
	if id, err := p.match(ctx, PlexSeries(1)); id != "" || err != nil {
		t.Fatalf("%q %v, want the stale empty answer and no error", id, err)
	}
	if c := n.count("POST", "/matches"); c != 2 {
		t.Errorf("a copy 31 days old with Plex down: %d requests in all, want 2 (one for this call)", c)
	}
}

// When the re-ask of an empty match fails with no copy left to answer for it
// (the cache cleanup took it in between), the empty answer stands: it is
// still Plex's, and the show stays complete.
func TestPlexMatchNoneReaskFailing(t *testing.T) {
	match := "POST 2 tvdb://1"
	answers := frieren()
	answers[match] = "match-none.json"
	p, n, dir := newPlexTest(t, answers)
	ctx := context.Background()
	if id, err := p.match(ctx, PlexSeries(1)); id != "" || err != nil {
		t.Fatalf("%q %v, want nothing and no error", id, err)
	}
	file := filepath.Join(dir, "plex", "match-show-tvdb-1.json")
	at := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
	answers[match] = "503 {}"
	p.f.SetTransport(plexPruneThenFail{t, n, file}) // test code removing its own file
	if id, err := p.match(ctx, PlexSeries(1)); id != "" || err != nil {
		t.Errorf("%q %v, want the empty answer and no error", id, err)
	}
	if c := n.count("POST", "/matches"); c != 2 {
		t.Errorf("%d requests in all, want 2 (the re-ask once)", c)
	}
}

// plexPruneThenFail removes a cache file, then answers as the fake does.
type plexPruneThenFail struct {
	t    *testing.T
	n    *plexNet
	path string
}

func (p plexPruneThenFail) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := os.Remove(p.path); err != nil {
		p.t.Error(err)
	}
	return p.n.RoundTrip(r)
}

// IMDb's score is the item's Rating entry with image imdb://image.rating,
// on a show or movie and on each episode; the entries of other images
// (TheMovieDb's, Rotten Tomatoes') are none. The item also has the key
// contentRating and the critics' rating, which differ from Rating only in
// name or case: all of them decode.
func TestPlexIMDbScore(t *testing.T) {
	answers := frieren()
	answers["GET /library/metadata/"+frierenShow] = `200 {"MediaContainer":{"Metadata":[{"title":"Frieren","contentRating":"TV-14","rating":9.5,
		"Rating":[{"image":"rottentomatoes://image.rating.ripe","type":"critic","value":9.4},
		{"image":"imdb://image.rating","type":"audience","value":9.3},{"image":"themoviedb://image.rating","type":"audience","value":8.7}]}]}}`
	answers["GET /library/metadata/"+yourName] = `200 {"MediaContainer":{"Metadata":[{"title":"Your Name.","contentRating":"PG",
		"Rating":[{"image":"themoviedb://image.rating","type":"audience","value":8.5},
		{"image":"rottentomatoes://image.rating.upright","type":"audience","value":9.6}]}]}}`
	answers["GET /library/metadata/"+frierenS1+"/children"] = `200 {"MediaContainer":{"totalSize":3,"Metadata":[
		{"index":1,"title":"One","contentRating":"TV-14","Rating":[{"image":"imdb://image.rating","type":"audience","value":8.9}]},
		{"index":2,"title":"Two","Rating":[{"image":"themoviedb://image.rating","type":"audience","value":7.7}]},
		{"index":3,"title":"Three"}]}}`
	p, _, _ := newPlexTest(t, answers)
	ctx := context.Background()
	s, err := p.Show(ctx, PlexSeries(424536))
	if err != nil || s.IMDb != 9.3 || s.Details.Ratings["US"] != "TV-14" {
		t.Errorf("show: IMDb score %v, content rating %v, %v; want 9.3 and TV-14", s.IMDb, s.Details.Ratings, err)
	}
	m, err := p.Show(ctx, PlexMovie(372058))
	if err != nil || m.IMDb != 0 || m.Title != "Your Name." {
		t.Errorf("movie with no IMDb entry: IMDb score %v, title %q, %v; want none", m.IMDb, m.Title, err)
	}
	eps, err := p.Episodes(ctx, PlexSeries(424536))
	if err != nil {
		t.Fatal(err)
	}
	var got []float64
	for _, e := range eps {
		if e.Season == 1 {
			got = append(got, e.Score)
		}
	}
	if !slices.Equal(got, []float64{8.9, 0, 0}) {
		t.Errorf("season 1 episodes' scores %v, want [8.9 0 0]", got)
	}
}

// A score entry whose value isn't a number is no score: the item, and the
// page it is on, still decode.
func TestPlexScoreNotANumber(t *testing.T) {
	answers := frieren()
	answers["GET /library/metadata/"+frierenShow] = `200 {"MediaContainer":{"Metadata":[{"title":"Frieren","contentRating":"TV-14",
		"Rating":[{"image":"imdb://image.rating","type":"audience","value":"7.0"}]}]}}`
	answers["GET /library/metadata/"+frierenS1+"/children"] = `200 {"MediaContainer":{"totalSize":2,"Metadata":[
		{"index":1,"title":"One","Rating":[{"image":"themoviedb://image.rating","value":null},{"image":"imdb://image.rating","value":8.9}]},
		{"index":2,"title":"Two","Rating":[{"image":"imdb://image.rating","type":"audience","value":"8.1"}]}]}}`
	p, _, _ := newPlexTest(t, answers)
	ctx := context.Background()
	s, err := p.Show(ctx, PlexSeries(424536))
	if err != nil || s.Title != "Frieren" || s.IMDb != 0 || s.Details.Ratings["US"] != "TV-14" {
		t.Errorf("show: title %q, IMDb score %v, content rating %v, %v; want Frieren, none and TV-14", s.Title, s.IMDb, s.Details.Ratings, err)
	}
	eps, err := p.Episodes(ctx, PlexSeries(424536))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range eps {
		if e.Season == 1 {
			got = append(got, fmt.Sprint(e.Title, " ", e.Score))
		}
	}
	if !slices.Equal(got, []string{"One 8.9", "Two 0"}) {
		t.Errorf("season 1 episodes %v, want [One 8.9 Two 0]", got)
	}
}
