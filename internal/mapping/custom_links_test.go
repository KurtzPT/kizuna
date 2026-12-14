package mapping

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kizuna/internal/fetch"
)

func TestCustomEntryLinkIDs(t *testing.T) {
	dir := t.TempDir()
	f := fetch.New(filepath.Join(dir, "cache"))
	f.SetTransport(lists{animeListsURL: goodAnimeLists, fribbURL: `[
		{"anidb_id": 1, "mal_id": 7, "animenewsnetwork_id": 8, "anilist_id": 9, "kitsu_id": 10},
		{"anidb_id": 3, "tvdb_id": 300, "mal_id": 30, "animenewsnetwork_id": 31, "anilist_id": 32, "kitsu_id": 33}]`})
	custom := `<anime-list>
<anime anidbid="1" tvdbid="111" defaulttvdbseason="2" malid="70" annid="80" anilistid="90" kitsuid="100"/>
<anime anidbid="3" tvdbid="333" defaulttvdbseason="1" malid="x"/>
</anime-list>`
	if err := os.WriteFile(filepath.Join(dir, customFile), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	l := &Lists{}
	if err := l.Load(context.Background(), f, dir); err != nil {
		t.Fatal(err)
	}
	type ids struct{ tvdb, season, mal, ann, anilist, kitsu int }
	for aid, want := range map[int]ids{
		1: {111, 2, 70, 80, 90, 100},
		3: {333, 1, 30, 31, 32, 33},
	} {
		e := l.ByAID(aid)
		if got := (ids{e.TVDB.ID, e.TVDB.Season, e.MAL, e.ANN, e.AniList, e.Kitsu}); got != want {
			t.Errorf("entry %d: got %+v, want %+v", aid, got, want)
		}
	}
	for _, c := range []struct {
		src, id string
		aid     int
	}{
		{"mal", "70", 1}, {"mal", "7", 0}, {"kitsu", "100", 1},
		{"mal", "30", 3}, {"anilist", "32", 3}, {"tvdb", "333", 3},
	} {
		if got := l.AIDFor(c.src, c.id); got != c.aid {
			t.Errorf("AIDFor(%q, %q) = %d, want %d", c.src, c.id, got, c.aid)
		}
	}
}
