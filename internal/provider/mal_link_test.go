package provider

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"kizuna/internal/fetch"
	"kizuna/internal/mapping"
	"kizuna/internal/sources"
)

// linkedXML is AniDB 100, a TV series of 26 episodes from 2006-04-05, whose
// resources link to these MyAnimeList and ANN entries, in this order.
func linkedXML(mal, ann []int) string {
	ids := func(typ string, list []int) string {
		var b strings.Builder
		b.WriteString(`<resource type="` + typ + `">`)
		for _, id := range list {
			b.WriteString(`<externalentity><identifier>` + strconv.Itoa(id) + `</identifier></externalentity>`)
		}
		return b.String() + `</resource>`
	}
	return `<anime id="100"><type>TV Series</type><episodecount>26</episodecount><startdate>2006-04-05</startdate>
<titles><title type="main" xml:lang="x-jat">Kizuna Test</title></titles><description>From AniDB.</description>
<resources>` + ids("1", ann) + ids("2", mal) + `</resources>
<episodes><episode><epno type="1">1</epno><title xml:lang="en">The Start</title></episode></episodes></anime>`
}

// malEntries: what MyAnimeList answers for each id, the summary naming it.
var malEntries = map[int]string{
	3791: `{"synopsis":"MAL special.","media_type":"special","num_episodes":1,"start_date":"2007-02-21"}`,
	857:  `{"synopsis":"MAL series.","media_type":"tv","num_episodes":25,"start_date":"2006-04-05"}`,
	900:  `{"synopsis":"MAL other series.","media_type":"tv","num_episodes":13,"start_date":"2006-04-05"}`,
}

const malPath = "api.myanimelist.net/v2/anime/"

// linkedProvider builds AniDB 100 with these links and this mapping entry,
// MyAnimeList answering malEntries (with client, "" = no client id) and ANN
// naming the entry asked in its summary.
func linkedProvider(t *testing.T, mal, ann []int, entry mapping.Entry, client string) (*Provider, *fakeNet) {
	t.Helper()
	anidb := linkedXML(mal, ann)
	net := &fakeNet{answer: func(path string, q map[string][]string) (int, string) {
		switch {
		case path == "api.anidb.net/httpapi":
			return 200, anidb
		case strings.HasPrefix(path, malPath):
			id, _ := strconv.Atoi(strings.TrimPrefix(path, malPath))
			if body, ok := malEntries[id]; ok {
				return 200, body
			}
		case path == "cdn.animenewsnetwork.com/encyclopedia/api.xml":
			id := q["anime"][0]
			return 200, `<ann><anime id="` + id + `" name="X"><info type="Plot Summary">ANN ` + id + `.</info></anime></ann>`
		}
		return 0, ""
	}}
	p := newTestProvider(t, net)
	f := fetch.New(t.TempDir())
	f.SetTransport(net)
	p.mal = sources.NewMAL(f, client)
	p.ann = sources.NewANN(f)
	f.ThrottleAll(0)
	entry.AID = 100
	p.lists.SetForTest(map[int]mapping.Entry{100: entry})
	return p, net
}

func buildLinked(t *testing.T, p *Provider) *Show {
	t.Helper()
	s, err := p.buildShow(context.Background(), "anidb-100")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The mapping's MyAnimeList and ANN ids come before the entries AniDB
// links to: Air Gear's AniDB entry lists its special first.
func TestSetAniDBLinksPreferMapping(t *testing.T) {
	for _, c := range []struct{ sources, want string }{{"mal", "MAL series."}, {"ann", "ANN 1."}} {
		t.Run(c.sources, func(t *testing.T) {
			t.Setenv("SUMMARY_SOURCES", c.sources)
			p, _ := linkedProvider(t, []int{3791, 857}, []int{2}, mapping.Entry{MAL: 857, ANN: 1}, "client")
			if s := buildLinked(t, p); s.Summary != c.want {
				t.Errorf("summary %q, want %q", s.Summary, c.want)
			}
		})
	}
}
