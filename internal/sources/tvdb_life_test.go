package sources

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"kizuna/internal/fetch"
)

const day = 24 * time.Hour

// backdateAll makes every file under dir age old (backdate's hour more).
func backdateAll(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			backdate(t, p, age)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TheTVDB's episode list judges its own life by its dates, read from its
// cached pages whatever their age: the latest date on any page decides.
// Finished: none of its pages is asked for 30 days and the stagger (under
// 40), and no login either; airing: asked again after 2 days.
func TestTVDBEpisodesJudgeTheirLife(t *testing.T) {
	recent := time.Now().Add(-3 * day).Format("2006-01-02")
	page0 := v4 + "/series/9/episodes/official/eng?page=0"
	page1 := v4 + "/series/9/episodes/official/eng?page=1"
	for _, c := range []struct {
		name  string
		aired string // page 1's episode; page 0's aired in 1999
		age   time.Duration
		asked bool
	}{
		{"finished, 10 days old", "1999-10-20", 10 * day, false},
		{"finished, 41 days old", "1999-10-20", 41 * day, true},
		{"airing, 1 day old", recent, 1 * day, false},
		{"airing, 3 days old", recent, 3 * day, true},
	} {
		dir := t.TempDir()
		answers := map[string]string{
			v4 + "/login": `{"data":{"token":"t4"}}`,
			page0: `{"data":{"episodes":[{"id":1,"seasonNumber":1,"number":1,"aired":"1999-10-01"}]},
				"links":{"next":"https://api4.thetvdb.com/v4/series/9/episodes/official/eng?page=1"}}`,
			page1: `{"data":{"episodes":[{"id":2,"seasonNumber":1,"number":2,"aired":"` + c.aired + `"}]},"links":{"next":null}}`,
		}
		f := fetch.New(dir)
		f.SetTransport(&tvdbNet{answers: answers})
		if _, err := NewTVDB(f, "v4key", "", "legacykey").Episodes(context.Background(), 9); err != nil {
			t.Fatal(err)
		}
		backdateAll(t, dir, c.age)

		f = fetch.New(dir) // a new start: no token, no memo
		n := &tvdbNet{answers: answers}
		f.SetTransport(n)
		eps, err := NewTVDB(f, "v4key", "", "legacykey").Episodes(context.Background(), 9)
		if err != nil || len(eps) != 2 {
			t.Fatalf("%s: %d episodes, %v; want 2", c.name, len(eps), err)
		}
		want := 0
		if c.asked {
			want = 1
		}
		for _, u := range []string{page0, page1} {
			if got := n.count(u); got != want {
				t.Errorf("%s: %s asked %d times, want %d", c.name, u, got, want)
			}
		}
		if !c.asked && len(n.asked) != 0 {
			t.Errorf("%s: asked %v, want nothing (no login either)", c.name, n.asked)
		}
	}
}

// A series' own records follow the phase the build gives: kept 7 days (2 for
// none here) while it airs, 30 days and the stagger once finished. A
// finished series' answers 10 days old cost no request and no login, with
// both keys set (the legacy-key check goes by the same life).
func TestTVDBShowRecordsFollowThePhase(t *testing.T) {
	answers := map[string]string{
		v4 + "/login":                     `{"data":{"token":"t4"}}`,
		v4 + "/series/9/translations/eng": `{"data":{"name":"Show","overview":"About it."}}`,
		v4 + "/series/9/artworks":         `{"data":{"artworks":[{"type":2,"image":"/p.jpg"}]}}`,
		v4 + "/series/9/extended": `{"data":{"firstAired":"1999-04-01",
			"seasons":[{"id":502,"number":2,"type":{"type":"official"}}]}}`,
		v4 + "/seasons/502/translations/eng": `{"data":{"overview":"Season two."}}`,
		v4 + "/seasons/502/extended":         `{"data":{"artwork":[{"type":7,"image":"/s.jpg"}]}}`,
	}
	ask := func(t *testing.T, tv *TVDB, ph Phase) {
		t.Helper()
		ctx := context.Background()
		if name, _, err := tv.Overview(ctx, 9, ph); err != nil || name != "Show" {
			t.Fatalf("Overview: %q, %v", name, err)
		}
		if a, err := tv.Art(ctx, 9, ph); err != nil || len(a.Posters) != 1 {
			t.Fatalf("Art: %+v, %v", a, err)
		}
		_, ids, err := tv.DetailsAndSeasons(ctx, 9, ph)
		if err != nil || ids[2] != 502 {
			t.Fatalf("DetailsAndSeasons: %v, %v", ids, err)
		}
		if o, err := tv.SeasonOverview(ctx, 9, 2, ph); err != nil || o != "Season two." {
			t.Fatalf("SeasonOverview: %q, %v", o, err)
		}
		if a, err := tv.SeasonArt(ctx, 9, 2, ids[2], ph); err != nil || len(a.Posters) != 1 {
			t.Fatalf("SeasonArt: %+v, %v", a, err)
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
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			f := fetch.New(dir)
			f.SetTransport(&tvdbNet{answers: answers})
			ask(t, NewTVDB(f, "v4key", "", "legacykey"), c.phase)
			backdateAll(t, dir, c.age)

			f = fetch.New(dir)
			n := &tvdbNet{answers: answers}
			f.SetTransport(n)
			ask(t, NewTVDB(f, "v4key", "", "legacykey"), c.phase)
			want := 0
			if c.asked {
				want = 1
			}
			for u := range answers {
				if u == v4+"/login" {
					continue
				}
				if got := n.count(u); got != want {
					t.Errorf("%s asked %d times, want %d", u, got, want)
				}
			}
			if !c.asked && len(n.asked) != 0 {
				t.Errorf("asked %v, want nothing (no login either)", n.asked)
			}
		})
	}
}

// The legacy v3 API keeps the same lives: its list judges itself, its
// series record follows the phase.
func TestTVDB3LifeByPhase(t *testing.T) {
	answers := map[string]string{
		v3 + "/login":                    `{"token":"t3"}`,
		v3 + "/series/9":                 `{"data":{"seriesName":"Show","runtime":"24"}}`,
		v3 + "/series/9/episodes?page=1": `{"data":[{"id":1,"airedSeason":1,"airedEpisodeNumber":1,"firstAired":"1999-10-20"}],"links":{"next":null}}`,
	}
	dir := t.TempDir()
	f := fetch.New(dir)
	f.SetTransport(&tvdbNet{answers: answers})
	tv := NewTVDB(f, "", "", "legacykey")
	ctx := context.Background()
	if _, err := tv.Episodes(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tv.Overview(ctx, 9, Finished); err != nil {
		t.Fatal(err)
	}
	backdateAll(t, dir, 10*day)

	f = fetch.New(dir)
	n := &tvdbNet{answers: answers}
	f.SetTransport(n)
	tv = NewTVDB(f, "", "", "legacykey")
	if eps, err := tv.Episodes(ctx, 9); err != nil || len(eps) != 1 || eps[0].Minutes != 24 {
		t.Fatalf("episodes %+v, %v", eps, err)
	}
	if name, _, err := tv.Overview(ctx, 9, Finished); err != nil || name != "Show" {
		t.Fatalf("Overview: %q, %v", name, err)
	}
	if len(n.asked) != 0 {
		t.Errorf("finished, 10 days old: asked %v, want nothing", n.asked)
	}
	if _, _, err := tv.Overview(ctx, 9, Airing); err != nil {
		t.Fatal(err)
	}
	if got := n.count(v3 + "/series/9"); got != 1 {
		t.Errorf("airing, 10 days old: series record asked %d times, want 1", got)
	}
}
