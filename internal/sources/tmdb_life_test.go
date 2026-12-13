package sources

import (
	"context"
	"testing"
	"time"

	"kizuna/internal/fetch"
)

// TheMovieDb's records follow the phase the caller gives: a show's season
// list and season files are kept 2 days and its details and images a week
// while it airs; once finished, 30 days and the stagger (under 40). Answers
// 10 days old cost a finished show nothing, an airing one every request, and
// at 41 days both are asked again.
func TestTMDBRecordsFollowThePhase(t *testing.T) {
	const (
		base = "api.themoviedb.org/3"
		q    = "?api_key=key&language=en-US"
		sq   = q + "&append_to_response=images&include_image_language=en,ja,null"
		iq   = "?api_key=key&include_image_language=en,ja,null"
	)
	answers := map[string]string{
		base + "/tv/77" + q:           `{"name":"Show","overview":"About it.","seasons":[{"season_number":1}]}`,
		base + "/tv/77/season/1" + sq: `{"overview":"Season one.","episodes":[{"episode_number":1,"name":"One"}],"images":{"posters":[{"file_path":"/s.jpg"}]}}`,
		base + "/tv/77" + q + "&append_to_response=aggregate_credits,content_ratings": `{"first_air_date":"1999-04-01","genres":[{"name":"Drama"}]}`,
		base + "/tv/77/images" + iq: `{"posters":[{"file_path":"/p.jpg"}]}`,
		base + "/movie/99" + q + "&append_to_response=credits,release_dates": `{"title":"Movie","overview":"A film.","release_date":"2001-07-20"}`,
		base + "/movie/99/images" + iq:                                       `{"posters":[{"file_path":"/m.jpg"}]}`,
	}
	ask := func(t *testing.T, tm *TMDB, ph Phase) {
		t.Helper()
		ctx := context.Background()
		if name, _, _, err := tm.Text(ctx, 77, false, ph); err != nil || name != "Show" {
			t.Fatalf("Text (show): %q, %v", name, err)
		}
		if name, _, _, err := tm.Text(ctx, 99, true, ph); err != nil || name != "Movie" {
			t.Fatalf("Text (movie): %q, %v", name, err)
		}
		if d, err := tm.Details(ctx, 77, false, ph); err != nil || d.Date != "1999-04-01" {
			t.Fatalf("Details (show): %+v, %v", d, err)
		}
		if d, err := tm.Details(ctx, 99, true, ph); err != nil || d.Date != "2001-07-20" {
			t.Fatalf("Details (movie): %+v, %v", d, err)
		}
		for _, id := range []struct {
			id    int
			movie bool
		}{{77, false}, {99, true}} {
			if a, err := tm.Art(ctx, id.id, id.movie, ph); err != nil || len(a.Posters) != 1 {
				t.Fatalf("Art %d: %+v, %v", id.id, a, err)
			}
		}
		if o, err := tm.SeasonOverview(ctx, 77, 1, ph); err != nil || o != "Season one." {
			t.Fatalf("SeasonOverview: %q, %v", o, err)
		}
		if a, err := tm.SeasonArt(ctx, 77, 1, ph); err != nil || len(a.Posters) != 1 {
			t.Fatalf("SeasonArt: %+v, %v", a, err)
		}
		if eps, posters, err := tm.EpisodesAndPosters(ctx, 77, ph); err != nil || len(eps) != 1 || len(posters[1]) != 1 {
			t.Fatalf("EpisodesAndPosters: %d episodes, %v, %v", len(eps), posters, err)
		}
	}
	for _, c := range []struct {
		name  string
		phase Phase
		age   time.Duration
		asked bool
	}{
		{"finished, 10 days old", Finished, 10 * day, false},
		{"airing, 10 days old", Airing, 10 * day, true},
		{"finished, 41 days old", Finished, 41 * day, true},
		{"airing, 41 days old", Airing, 41 * day, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			f := fetch.New(dir)
			f.SetTransport(&tvdbNet{answers: answers})
			tm := NewTMDB(f, "key")
			f.ThrottleAll(0) // after NewTMDB: it sets its host's gap
			ask(t, tm, c.phase)
			backdateAll(t, dir, c.age)

			f = fetch.New(dir)
			n := &tvdbNet{answers: answers}
			f.SetTransport(n)
			tm = NewTMDB(f, "key")
			f.ThrottleAll(0)
			ask(t, tm, c.phase)
			want := 0
			if c.asked {
				want = 1
			}
			for u := range answers {
				if got := n.count(u); got != want {
					t.Errorf("%s asked %d times on the second run, want %d", u, got, want)
				}
			}
		})
	}
}
