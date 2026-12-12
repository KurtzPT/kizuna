package sources

import (
	"encoding/json"
	"testing"
)

// A record's IMDb id is its remoteIds entry named IMDB; other sites' ids and
// an id that is no title are not it.
func TestEpisodeRecordIMDbID(t *testing.T) {
	for _, c := range []struct{ name, json, want string }{
		{"imdb among others", `{"data":{"remoteIds":[{"id":"12","sourceName":"TheMovieDB.com"},{"id":"tt0953916","sourceName":"IMDB","type":2}]}}`, "tt0953916"},
		{"none", `{"data":{"remoteIds":[{"id":"12","sourceName":"TheMovieDB.com"}]}}`, ""},
		{"no remoteIds", `{"data":{}}`, ""},
		{"not a title id", `{"data":{"remoteIds":[{"id":"nm1","sourceName":"IMDB"}]}}`, ""},
	} {
		var r episodeRecord
		if err := json.Unmarshal([]byte(c.json), &r); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := r.crew().IMDb; got != c.want {
			t.Errorf("%s: IMDb %q, want %q", c.name, got, c.want)
		}
	}
}
