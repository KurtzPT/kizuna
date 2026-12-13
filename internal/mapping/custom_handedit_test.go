package mapping

import (
	"testing"

	"kizuna/internal/handedit"
)

// anime-list-custom.xml as users edit it: a byte order mark, CRLF, huge
// numbers, a file cut short.
func TestCustomFileHandEdited(t *testing.T) {
	sample := `<anime-list>
  <anime anidbid="1234" tvdbid="56789" defaulttvdbseason="2" episodeoffset="3" tmdbtv="77" tmdbseason="1" tmdboffset="2" imdbid="tt1">
    <name>My Show Season 2</name>
    <mapping-list>
      <mapping anidbseason="1" tvdbseason="0">;9-1;18-2+3;</mapping>
      <mapping anidbseason="1" tvdbseason="1" start="10" end="17" offset="-1"/>
    </mapping-list>
  </anime>
  <anime anidbid="12a" tvdbid="5"/>
  <anime anidbid="99" tvdbid="movie" tmdbid="12"/>
</anime-list>
`
	handedit.Check(t, []byte(sample), func(data []byte) any {
		list, err := parseAnimeListsFile(data, customFile)
		var msg string
		if err != nil {
			msg = err.Error()
		}
		return [2]any{list, msg}
	})
}
