package sources

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"kizuna/internal/fetch"
)

// tvdbNet answers TheTVDB requests from a map of "host/path?query" to JSON
// and records what was asked.
type tvdbNet struct {
	mu      sync.Mutex
	answers map[string]string
	asked   []string
	lang    []string // Accept-Language of each non-login request
}

func (n *tvdbNet) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL.Host + r.URL.Path
	if r.URL.RawQuery != "" {
		u += "?" + r.URL.RawQuery
	}
	n.mu.Lock()
	n.asked = append(n.asked, u)
	if !strings.HasSuffix(r.URL.Path, "/login") {
		n.lang = append(n.lang, r.Header.Get("Accept-Language"))
	}
	body, ok := n.answers[u]
	n.mu.Unlock()
	code := http.StatusOK
	if c, rest, found := strings.Cut(body, " "); found && len(c) == 3 && c[0] >= '1' && c[0] <= '5' { // "400 {...}"
		code, _ = strconv.Atoi(c)
		body = rest
	}
	if !ok {
		code, body = http.StatusNotFound, `{"Error":"Resource not found"}`
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func newTVDBTest(t *testing.T, answers map[string]string, key, pin, legacy string) (*TVDB, *tvdbNet) {
	t.Helper()
	f := fetch.New(t.TempDir())
	f.ThrottleAll(0) // no host waits, the one NewTVDB sets included
	n := &tvdbNet{answers: answers}
	f.SetTransport(n)
	return NewTVDB(f, key, pin, legacy), n
}

const v3 = "api.thetvdb.com"

func TestTVDBLegacyKey(t *testing.T) {
	tv, n := newTVDBTest(t, map[string]string{
		v3 + "/login": `{"token":"t3"}`,
		v3 + "/series/9": `{"data":{"seriesName":"Show","overview":"About it.","firstAired":"2023-09-29",
			"genre":["Anime","Fantasy"],"rating":"TV-14","runtime":"25",
			"poster":"v4/series/9/posters/main.jpg","fanart":"v4/series/9/backgrounds/main.jpg"}}`,
		v3 + "/series/9/episodes?page=1": `{"links":{"next":2},"data":[
			{"airedSeason":1,"airedEpisodeNumber":2,"absoluteNumber":2,"episodeName":"Two","firstAired":"2023-10-06","filename":"v4/episode/2/screencap/a.jpg"},
			{"airedSeason":1,"airedEpisodeNumber":1,"absoluteNumber":1,"episodeName":"One","overview":"First.","firstAired":"2023-09-29",
				"directors":["Dir A"," ","Dir A"],"writers":["Writer A","Writer B"]}]}`,
		v3 + "/series/9/episodes?page=2": `{"links":{"next":null},"data":[
			{"airedSeason":0,"airedEpisodeNumber":1,"absoluteNumber":null,"episodeName":"Special"},
			{"airedSeason":null,"airedEpisodeNumber":5,"episodeName":"unplaced"}]}`,
		v3 + "/series/9/actors": `{"data":[{"name":"B","role":"Second","sortOrder":2},{"name":"A","role":"First","sortOrder":0,"image":"v4/actor/1/photo/a.jpg"}]}`,
		v3 + "/series/9/images/query?keyType=poster": `{"data":[
			{"fileName":"v4/series/9/posters/low.jpg","ratingsInfo":{"average":2}},
			{"fileName":"v4/series/9/posters/main.jpg","ratingsInfo":{"average":0}},
			{"fileName":"v4/series/9/posters/high.jpg","ratingsInfo":{"average":9}}]}`,
		// no fanart query answer: only the series' own background
	}, "", "", "legacy")
	ctx := context.Background()
	if tv.API() != "v3" || !tv.Enabled() {
		t.Fatalf("API %q enabled %v, want v3", tv.API(), tv.Enabled())
	}

	eps, _, err := tv.Episodes(ctx, 9)
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 3 {
		t.Fatalf("got %d episodes, want 3: %+v", len(eps), eps)
	}
	if e := eps[0]; e.Season != 1 || e.Number != 1 || e.Absolute != 1 || e.Title != "One" || e.Summary != "First." || e.Minutes != 25 {
		t.Errorf("first episode %+v", e)
	}
	if e := eps[0]; strings.Join(e.Directors, ",") != "Dir A" || strings.Join(e.Writers, ",") != "Writer A,Writer B" {
		t.Errorf("crew: directors %q writers %q", e.Directors, e.Writers)
	}
	if crew, pending := tv.EpisodeRecords(ctx, []int{1, 2}, Airing); crew != nil || pending {
		t.Errorf("legacy key: EpisodeRecords %v %v, want nothing (v3 lists carry the crew)", crew, pending)
	}
	if e := eps[1]; e.Thumb != "https://artworks.thetvdb.com/banners/v4/episode/2/screencap/a.jpg" {
		t.Errorf("thumb %q", e.Thumb)
	}
	if e := eps[2]; e.Season != 0 || e.Absolute != 0 || e.Title != "Special" { // specials last
		t.Errorf("special %+v", e)
	}

	if name, ov, err := tv.Overview(ctx, 9, Airing); name != "Show" || ov != "About it." || err != nil {
		t.Errorf("overview %q %q %v", name, ov, err)
	}

	d, _, err := tv.DetailsAndSeasons(ctx, 9, Airing)
	switch {
	case err != nil:
		t.Errorf("details: %v", err)
	case d.Date != "2023-09-29" || len(d.Genres) != 2:
		t.Errorf("date %q genres %v", d.Date, d.Genres)
	case d.Rating([]string{"US"}) != "TV-14":
		t.Errorf("rating %v", d.Ratings)
	case len(d.Cast) != 2 || d.Cast[0].Name != "A" || d.Cast[0].Photo != "https://artworks.thetvdb.com/banners/v4/actor/1/photo/a.jpg":
		t.Errorf("cast %+v", d.Cast)
	}

	a, err := tv.Art(ctx, 9, Airing)
	if err != nil {
		t.Errorf("art: %v", err)
	}
	const banners = "https://artworks.thetvdb.com/banners/v4/series/9/"
	wantPosters := []string{banners + "posters/main.jpg", banners + "posters/high.jpg", banners + "posters/low.jpg"}
	if strings.Join(a.Posters, " ") != strings.Join(wantPosters, " ") {
		t.Errorf("posters %v, want %v", a.Posters, wantPosters)
	}
	if len(a.Backgrounds) != 1 || a.Backgrounds[0] != banners+"backgrounds/main.jpg" || len(a.Logos) != 0 {
		t.Errorf("backgrounds %v logos %v", a.Backgrounds, a.Logos)
	}

	for i, l := range n.lang {
		if l != "en" {
			t.Errorf("request %d: Accept-Language %q, want en", i, l)
		}
	}
	logins := 0
	for _, u := range n.asked {
		if strings.HasPrefix(u, "api4.") {
			t.Errorf("legacy key called v4: %s", u)
		}
		if u == v3+"/login" {
			logins++
		}
	}
	if logins != 1 {
		t.Errorf("%d v3 logins, want 1", logins)
	}
}

// v4 episode crew: records past the time budget are fetched in the
// background (pending), and the next call has them from the cache.
func TestTVDBEpisodeCrewBackground(t *testing.T) {
	tv, n := newTVDBTest(t, map[string]string{
		v4 + "/login": `{"data":{"token":"t4"}}`,
		v4 + "/episodes/1/extended": `{"data":{"characters":[{"personName":"D2","peopleType":"Director","sort":2},
			{"personName":"D1","peopleType":"Director","sort":1},{"personName":"W","peopleType":"Writer"}]}}`,
		v4 + "/episodes/2/extended": `{"data":{"characters":[]}}`,
	}, "v4key", "", "")
	ctx := context.Background()
	old := crewBudget
	crewBudget = 0 // everything goes to the background
	defer func() { crewBudget = old }()
	if crew, pending := tv.EpisodeRecords(ctx, []int{1, 2, 3, 1}, Airing); !pending || len(crew) != 0 {
		t.Fatalf("over budget: crew %v pending %v, want none and pending", crew, pending)
	}
	tv.crewQueue.Wait()
	tv.crewMu.Lock()
	left := len(tv.crewQueued)
	tv.crewMu.Unlock()
	if left != 0 {
		t.Fatalf("%d records still queued after the background ended", left)
	}
	crew, pending := tv.EpisodeRecords(ctx, []int{1, 2, 3}, Airing)
	if pending || strings.Join(crew[1].Crew.Directors, ",") != "D1,D2" || strings.Join(crew[1].Crew.Writers, ",") != "W" {
		t.Errorf("after the background: crew %+v pending %v", crew, pending)
	}
	if _, ok := crew[3]; ok {
		t.Error("episode 3 has no record (404): want no crew")
	}
	for _, u := range []string{v4 + "/episodes/1/extended", v4 + "/episodes/3/extended"} {
		if c := n.count(u); c != 1 {
			t.Errorf("%s asked %d times, want 1 (cached / failure remembered)", u, c)
		}
	}
}

// With both keys set, the v4 key is used and the legacy key never is.
func TestTVDBV4KeyWins(t *testing.T) {
	tv, n := newTVDBTest(t, map[string]string{
		"api4.thetvdb.com/v4/login":                     `{"data":{"token":"t4"}}`,
		"api4.thetvdb.com/v4/series/9/translations/eng": `{"data":{"name":"Show v4","overview":"v4 text"}}`,
	}, "v4key", "1234", "legacy")
	if tv.API() != "v4" {
		t.Fatalf("API %q, want v4", tv.API())
	}
	if name, _, _ := tv.Overview(context.Background(), 9, Airing); name != "Show v4" {
		t.Errorf("name %q", name)
	}
	for _, u := range n.asked {
		if strings.HasPrefix(u, v3) {
			t.Errorf("v4 key set, but v3 was called: %s", u)
		}
	}
}

// The legacy v3 API has no season records (its only season data is the
// season numbers of /series/{id}/episodes/summary), so a season gives no
// text and costs no request.
func TestTVDBLegacySeasonOverview(t *testing.T) {
	tv, n := newTVDBTest(t, map[string]string{v3 + "/login": `{"token":"t3"}`}, "", "", "legacy")
	if got, err := tv.SeasonOverview(context.Background(), 9, 2, Airing); got != "" || err != nil {
		t.Errorf("v3 season: %q %v, want none", got, err)
	}
	if len(n.asked) != 0 {
		t.Errorf("asked %v, want nothing", n.asked)
	}
}

func TestTVDBNoKey(t *testing.T) {
	tv, _ := newTVDBTest(t, nil, "", "", "")
	if tv.Enabled() || tv.API() != "" {
		t.Errorf("enabled %v API %q, want off", tv.Enabled(), tv.API())
	}
}

func (n *tvdbNet) count(u string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := 0
	for _, a := range n.asked {
		if a == u {
			c++
		}
	}
	return c
}

// A rejected v4 key (here: no PIN) hands over to the legacy key, once.
func TestTVDBFallsBackToLegacyKey(t *testing.T) {
	tv, n := newTVDBTest(t, map[string]string{
		"api4.thetvdb.com/v4/login": `400 {"status":"failure","message":"InvalidValueType: pin required"}`,
		v3 + "/login":               `{"token":"t3"}`,
		v3 + "/series/9":            `{"data":{"seriesName":"Show v3","overview":"v3 text"}}`,
	}, "v4key", "", "legacy")
	if tv.API() != "v4" {
		t.Fatalf("before the first call: API %q, want v4", tv.API())
	}
	for range 3 {
		if name, _, _ := tv.Overview(context.Background(), 9, Airing); name != "Show v3" {
			t.Fatalf("name %q, want the legacy API's", name)
		}
	}
	if tv.API() != "v3" {
		t.Errorf("API %q after the fallback, want v3", tv.API())
	}
	if c := n.count("api4.thetvdb.com/v4/login"); c != 1 {
		t.Errorf("v4 login tried %d times, want 1", c)
	}
	if c := n.count(v3 + "/login"); c != 1 {
		t.Errorf("v3 login tried %d times, want 1", c)
	}
}

// A v4 login that fails for another reason (TheTVDB down) is no reason to
// give up the v4 key.
func TestTVDBNoFallbackOnServerError(t *testing.T) {
	tv, n := newTVDBTest(t, map[string]string{
		"api4.thetvdb.com/v4/login": `503 {}`,
		v3 + "/login":               `{"token":"t3"}`,
	}, "v4key", "", "legacy")
	_, _, _ = tv.Overview(context.Background(), 9, Airing)
	if tv.API() != "v4" {
		t.Errorf("API %q, want v4", tv.API())
	}
	if c := n.count(v3 + "/login"); c != 0 {
		t.Errorf("v3 login tried %d times, want 0", c)
	}
}

// slowLogin holds every TVDB login until release is closed.
type slowLogin struct {
	*tvdbNet
	started chan struct{} // gets one value per login that reached the network
	release chan struct{}
}

func (s slowLogin) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/login") {
		s.started <- struct{}{}
		<-s.release
	}
	return s.tvdbNet.RoundTrip(r)
}

// A login waiting on the network blocks nobody else: a call answered from
// the cache goes ahead, callers that need a token share the one login, and
// one that gives up while waiting returns at once.
func TestTVDBLoginDoesNotBlock(t *testing.T) {
	dir := t.TempDir()
	f := fetch.New(dir)
	n := slowLogin{&tvdbNet{answers: map[string]string{
		"api4.thetvdb.com/v4/login":                     `{"data":{"token":"t4"}}`,
		"api4.thetvdb.com/v4/series/9/translations/eng": `{"data":{"name":"Show 9"}}`,
		"api4.thetvdb.com/v4/series/8/translations/eng": `{"data":{"name":"Show 8"}}`,
	}}, make(chan struct{}, 10), make(chan struct{})}
	f.SetTransport(n)
	if err := fetch.WriteFile(filepath.Join(dir, "tvdb", "7", "eng.json"), []byte(`{"data":{"name":"Cached 7"}}`)); err != nil {
		t.Fatal(err)
	}
	tv := NewTVDB(f, "v4key", "", "legacy") // both keys: every call checks the v4 key first

	names := make(chan string, 2)
	for _, id := range []int{9, 8} {
		go func() {
			name, _, err := tv.Overview(context.Background(), id, Airing)
			if err != nil {
				t.Error(err)
			}
			names <- name
		}()
	}
	<-n.started // the login is now waiting on the network

	cached := make(chan string, 1)
	go func() { name, _, _ := tv.Overview(context.Background(), 7, Airing); cached <- name }()
	select {
	case name := <-cached:
		if name != "Cached 7" {
			t.Errorf("cached call: %q", name)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a call answered from the cache waited for the login")
	}

	gaveUp, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := tv.login(gaveUp); err == nil {
		t.Error("login with a given-up ctx: want an error")
	}

	close(n.release)
	got := map[string]bool{<-names: true, <-names: true}
	if !got["Show 9"] || !got["Show 8"] {
		t.Errorf("names %v, want both shows", got)
	}
	if c := n.count("api4.thetvdb.com/v4/login"); c != 1 {
		t.Errorf("v4 login sent %d times, want 1 shared by every caller", c)
	}
	if tv.API() != "v4" {
		t.Errorf("API %q, want v4", tv.API())
	}
}

// The legacy v3 API's season art is the season's posters (keyType=season,
// subKey=the season number), best rated first; it has no season
// backgrounds. A season without posters (404) gives none and no error.
func TestTVDBLegacySeasonArt(t *testing.T) {
	tv, n := newTVDBTest(t, map[string]string{
		v3 + "/login": `{"token":"t3"}`,
		v3 + "/series/9/images/query?keyType=season&subKey=2": `{"data":[
			{"fileName":"seasons/9-2.jpg","keyType":"season","subKey":"2","ratingsInfo":{"average":1}},
			{"fileName":"seasons/9-2-2.jpg","keyType":"season","subKey":"2","ratingsInfo":{"average":8}}]}`,
	}, "", "", "legacy")
	ctx := context.Background()
	a, err := tv.SeasonArt(ctx, 9, 2, 0, Airing)
	const b = "https://artworks.thetvdb.com/banners/seasons/"
	if err != nil || strings.Join(a.Posters, " ") != b+"9-2-2.jpg "+b+"9-2.jpg" || len(a.Backgrounds) != 0 {
		t.Errorf("season 2: %+v %v", a, err)
	}
	if a, err := tv.SeasonArt(ctx, 9, 3, 0, Airing); err != nil || len(a.Posters) != 0 {
		t.Errorf("season 3: %+v %v, want none", a, err)
	}
	if _, ids, _ := tv.DetailsAndSeasons(ctx, 9, Airing); ids != nil {
		t.Errorf("season ids %v, want none (v3 goes by number)", ids)
	}
	if c := n.count(v3 + "/series/9/images/query?keyType=season&subKey=2"); c != 1 {
		t.Errorf("asked %d times, want 1", c)
	}
}

// v3 answers a list it has nothing in (fanart, a season's posters, the
// actors) with a 404. That answer is kept a day: the builds after the first
// ask nothing, and once its day is up the lists are asked again.
func TestTVDBLegacyNoneRemembered(t *testing.T) {
	dir := t.TempDir()
	f := fetch.New(dir)
	n := &tvdbNet{answers: map[string]string{
		v3 + "/login":    `{"token":"t3"}`,
		v3 + "/series/9": `{"data":{"seriesName":"Show","poster":"p.jpg","fanart":"f.jpg"}}`,
		v3 + "/series/9/images/query?keyType=poster": `{"data":[{"fileName":"x.jpg"}]}`,
		// fanart, season 1's posters and the actors: 404
	}}
	f.SetTransport(n)
	tv := NewTVDB(f, "", "", "legacy")
	ctx := context.Background()
	none := []string{v3 + "/series/9/images/query?keyType=fanart", v3 + "/series/9/images/query?keyType=season&subKey=1",
		v3 + "/series/9/actors"}
	build := func() {
		t.Helper()
		if a, err := tv.Art(ctx, 9, Airing); err != nil || len(a.Posters) != 2 || len(a.Backgrounds) != 1 {
			t.Errorf("art %+v %v", a, err)
		}
		if a, err := tv.SeasonArt(ctx, 9, 1, 0, Airing); err != nil || len(a.Posters) != 0 {
			t.Errorf("season 1 art %+v %v, want none", a, err)
		}
		if d, _, err := tv.DetailsAndSeasons(ctx, 9, Airing); err != nil || len(d.Cast) != 0 {
			t.Errorf("details %+v %v, want no cast and no error", d, err)
		}
	}
	for b := 1; b <= 3; b++ {
		build()
		for _, u := range none {
			if c := n.count(u); c != 1 {
				t.Errorf("build %d: %s asked %d times, want 1", b, u, c)
			}
		}
	}
	for _, key := range []string{"fanart.json", "season-1.json", "actors.json"} {
		backdate(t, filepath.Join(dir, "tvdb3", "9", key+".notfound"), 24*time.Hour)
	}
	build()
	for _, u := range none {
		if c := n.count(u); c != 2 {
			t.Errorf("after a day: %s asked %d times in all, want 2", u, c)
		}
	}
}
