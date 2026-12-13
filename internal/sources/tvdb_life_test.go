package sources

import (
	"context"
	"errors"
	"io/fs"
	"os"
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

// lifeTVDB is a TheTVDB client on the cache dir, answered by answers, with
// no throttle; with both keys, so the legacy-key check runs.
func lifeTVDB(dir string, answers map[string]string, key, legacy string) (*TVDB, *tvdbNet) {
	f := fetch.New(dir)
	n := &tvdbNet{answers: answers}
	f.SetTransport(n)
	tv := NewTVDB(f, key, "", legacy)
	f.ThrottleAll(0) // after NewTVDB: it sets its host's gap
	return tv, n
}

// TheTVDB's episode list judges its own life by its cached pages' dates,
// read whatever their age and with no request: the latest date on any page
// decides. Finished: no page is asked for 30 days and the stagger (under
// 40), and no login either; airing: asked again after 2 days. A page the
// cache lacks makes the list airing: it may hold the latest episodes.
// Episodes gives the phase of the list it returns.
func TestTVDBEpisodesJudgeTheirLife(t *testing.T) {
	recent := time.Now().Add(-3 * day).Format("2006-01-02")
	page0 := v4 + "/series/9/episodes/official/eng?page=0"
	page1 := v4 + "/series/9/episodes/official/eng?page=1"
	for _, c := range []struct {
		name    string
		aired   string // page 1's episode; page 0's aired in 1999
		age     time.Duration
		noPage1 bool // page 1 isn't in the cache
		asked   bool
		phase   Phase
	}{
		{name: "finished, 10 days old", aired: "1999-10-20", age: 10 * day, phase: Finished},
		{name: "finished, 41 days old", aired: "1999-10-20", age: 41 * day, asked: true, phase: Finished},
		{name: "finished, 10 days old, page 1 not cached", aired: "1999-10-20", age: 10 * day, noPage1: true, asked: true, phase: Finished},
		{name: "airing, 1 day old", aired: recent, age: 1 * day, phase: Airing},
		{name: "airing, 3 days old", aired: recent, age: 3 * day, asked: true, phase: Airing},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			answers := map[string]string{
				v4 + "/login": `{"data":{"token":"t4"}}`,
				page0: `{"data":{"episodes":[{"id":1,"seasonNumber":1,"number":1,"aired":"1999-10-01"}]},
					"links":{"next":"https://api4.thetvdb.com/v4/series/9/episodes/official/eng?page=1"}}`,
				page1: `{"data":{"episodes":[{"id":2,"seasonNumber":1,"number":2,"aired":"` + c.aired + `"}]},"links":{"next":null}}`,
			}
			tv, _ := lifeTVDB(dir, answers, "v4key", "legacykey")
			if _, _, err := tv.Episodes(context.Background(), 9); err != nil {
				t.Fatal(err)
			}
			backdateAll(t, dir, c.age)
			if c.noPage1 {
				if err := os.Remove(filepath.Join(dir, "tvdb", "9", "episodes-1.json")); err != nil {
					t.Fatal(err)
				}
			}

			tv, n := lifeTVDB(dir, answers, "v4key", "legacykey") // a new start: no token, no memo
			eps, ph, err := tv.Episodes(context.Background(), 9)
			if err != nil || len(eps) != 2 || ph != c.phase {
				t.Fatalf("%d episodes, %v, %v; want 2, %v", len(eps), ph, err, c.phase)
			}
			for _, u := range []string{page0, page1} {
				want := 0
				if c.asked {
					want = 1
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

// A list that comes back incomplete is airing, whatever the pages that came
// say: the missing ones may hold the latest episodes. Its expired pages are
// downloaded all the same, and the failing page is asked once per call. A
// page past the last that answers 404 ends the list and is asked once.
func TestTVDBEpisodesIncomplete(t *testing.T) {
	page0 := v4 + "/series/9/episodes/official/eng?page=0"
	page1 := v4 + "/series/9/episodes/official/eng?page=1"
	answers := map[string]string{
		v4 + "/login": `{"data":{"token":"t4"}}`,
		page0: `{"data":{"episodes":[{"id":1,"seasonNumber":1,"number":1,"aired":"1999-10-01"}]},
			"links":{"next":"https://api4.thetvdb.com/v4/series/9/episodes/official/eng?page=1"}}`,
		page1: `500 {"status":"failure"}`,
	}
	dir := t.TempDir()
	tv, _ := lifeTVDB(dir, answers, "v4key", "")
	eps, ph, err := tv.Episodes(context.Background(), 9)
	if !errors.Is(err, ErrIncomplete) || len(eps) != 1 || ph != Airing {
		t.Fatalf("%d episodes, %v, %v; want 1, airing, incomplete", len(eps), ph, err)
	}
	backdateAll(t, dir, 3*day)
	tv, n := lifeTVDB(dir, answers, "v4key", "")
	if _, _, err := tv.Episodes(context.Background(), 9); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err %v, want incomplete", err)
	}
	if n.count(page0) != 1 || n.count(page1) != 1 {
		t.Errorf("page 0 asked %d times, page 1 %d; want 1 each (page 0 expired)", n.count(page0), n.count(page1))
	}

	answers[page1] = `404 {"Error":"Resource not found"}`
	tv, n = lifeTVDB(t.TempDir(), answers, "v4key", "")
	if eps, _, err := tv.Episodes(context.Background(), 9); err != nil || len(eps) != 1 {
		t.Fatalf("%d episodes, %v; want 1, the 404 page past the last ends the list", len(eps), err)
	}
	if got := n.count(page1); got != 1 {
		t.Errorf("the 404 page asked %d times, want 1", got)
	}
}

// A series' own records follow the phase the build gives: kept 7 days while
// it airs, 30 days and the stagger once finished. A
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
			tv, _ := lifeTVDB(dir, answers, "v4key", "legacykey")
			ask(t, tv, c.phase)
			backdateAll(t, dir, c.age)

			tv, n := lifeTVDB(dir, answers, "v4key", "legacykey")
			ask(t, tv, c.phase)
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
	tv, _ := lifeTVDB(dir, answers, "", "legacykey")
	ctx := context.Background()
	if _, _, err := tv.Episodes(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tv.Overview(ctx, 9, Finished); err != nil {
		t.Fatal(err)
	}
	backdateAll(t, dir, 10*day)

	tv, n := lifeTVDB(dir, answers, "", "legacykey")
	if eps, _, err := tv.Episodes(ctx, 9); err != nil || len(eps) != 1 || eps[0].Minutes != 24 {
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
