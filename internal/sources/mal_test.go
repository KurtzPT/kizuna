package sources

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"kizuna/internal/fetch"
)

const malURL = "api.myanimelist.net/v2/anime/%d?fields=synopsis,main_picture,genres,studios,start_date,rating,media_type,num_episodes"

// MAL's anime details (API v2, documented shape): the rewrite credit is
// cut from the synopsis, the rating mapped to the US label, the large
// picture preferred, the medium one when there's no large. The type and
// episode count are read, and the answer is cached under the v3 key (the
// fields MAL is asked for are in malURL).
func TestMALAnime(t *testing.T) {
	f := fetch.New(t.TempDir())
	f.SetTransport(&tvdbNet{answers: map[string]string{
		fmt.Sprintf(malURL, 52991): `{"id": 52991, "title": "Sousou no Frieren",
		  "main_picture": {"medium": "https://cdn.myanimelist.net/images/anime/1015/138006.jpg",
		    "large": "https://cdn.myanimelist.net/images/anime/1015/138006l.jpg"},
		  "synopsis": "  During their decade-long quest...\n\n[Written by MAL Rewrite]\n", "mean": 9.3,
		  "genres": [{"id": 2, "name": "Adventure"}, {"id": 8, "name": "Drama"}],
		  "studios": [{"id": 11, "name": "Madhouse"}, {"id": 2, "name": "Other"}],
		  "start_date": "2023-09-29", "rating": "pg_13", "media_type": "tv", "num_episodes": 28}`,
		fmt.Sprintf(malURL, 1): `{"id": 1, "title": "Cowboy Bebop",
		  "main_picture": {"medium": "https://cdn.myanimelist.net/images/anime/4/19644.jpg"},
		  "synopsis": "Bounty hunters.", "genres": [], "studios": [], "start_date": "1998-04", "rating": "unknown"}`,
	}})
	m := NewMAL(f, "client")
	ctx := context.Background()
	a, err := m.Anime(ctx, 52991, Airing)
	if err != nil {
		t.Fatal(err)
	}
	if a.Synopsis != "During their decade-long quest..." || a.Poster != "https://cdn.myanimelist.net/images/anime/1015/138006l.jpg" {
		t.Errorf("synopsis %q poster %q", a.Synopsis, a.Poster)
	}
	d := a.Details
	if d.Date != "2023-09-29" || strings.Join(d.Genres, ",") != "Adventure,Drama" || d.Studio != "Madhouse" || d.Ratings["US"] != "PG-13" {
		t.Errorf("details %+v", d)
	}
	if a.MediaType != "tv" || a.Episodes != 28 {
		t.Errorf("type %q, %d episodes, want tv, 28", a.MediaType, a.Episodes)
	}
	if _, _, ok := f.Cached("mal/v3-52991.json"); !ok {
		t.Error("the answer isn't cached under mal/v3-52991.json")
	}

	b, err := m.Anime(ctx, 1, Airing)
	if err != nil {
		t.Fatal(err)
	}
	if b.Synopsis != "Bounty hunters." || b.Poster != "https://cdn.myanimelist.net/images/anime/4/19644.jpg" ||
		b.Details.Date != "1998-04" || b.Details.Studio != "" || len(b.Details.Ratings) != 0 {
		t.Errorf("medium poster, unknown rating: %+v", b)
	}
	if _, err := NewMAL(f, "").Anime(ctx, 1, Airing); err == nil {
		t.Error("no client id: want an error")
	}
}

// MyAnimeList's request carries the client id in a header, which Go would
// carry to whatever host a redirect names: a redirect isn't followed.
func TestMALNoRedirect(t *testing.T) {
	f := fetch.New(t.TempDir())
	var mu sync.Mutex
	var asked []string
	f.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		asked = append(asked, r.URL.Host+" "+r.Header.Get("X-MAL-CLIENT-ID"))
		mu.Unlock()
		h := http.Header{}
		if r.URL.Host == "api.myanimelist.net" {
			h.Set("Location", "https://elsewhere.example/x")
			return &http.Response{StatusCode: http.StatusFound, Header: h, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(`{"synopsis":"x"}`)), Request: r}, nil
	}))
	m := NewMAL(f, "client-secret")
	f.ThrottleAll(0)
	if a, err := m.Anime(context.Background(), 1, Airing); err == nil {
		t.Errorf("%+v, want the redirect as an error", a)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || asked[0] != "api.myanimelist.net client-secret" {
		t.Errorf("asked %q, want MyAnimeList only", asked)
	}
}
