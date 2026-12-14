package provider

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"kizuna/internal/fetch"
	"kizuna/internal/mapping"
	"kizuna/internal/report"
	"kizuna/internal/sources"
)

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

var malEntries = map[int]string{
	3791: `{"synopsis":"MAL special.","media_type":"special","num_episodes":1,"start_date":"2007-02-21"}`,
	857:  `{"synopsis":"MAL series.","media_type":"tv","num_episodes":25,"start_date":"2006-04-05"}`,
	900:  `{"synopsis":"MAL other series.","media_type":"tv","num_episodes":13,"start_date":"2006-04-05"}`,
}

const malPath = "api.myanimelist.net/v2/anime/"

// The fake answers 404 for an id malEntries doesn't hold; unreachable gets no answer.
const gone1, gone2, unreachable = 404, 405, 500

const withClientID, noClientID = "client", ""

func linkedProvider(t *testing.T, mal, ann []int, entry mapping.Entry, malClientID string) (*Provider, *fakeNet) {
	t.Helper()
	anidb := linkedXML(mal, ann)
	net := &fakeNet{drop: func(path string, _ map[string][]string) bool { return path == malPath+strconv.Itoa(unreachable) }}
	net.answer = func(path string, q map[string][]string) (int, string) {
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
	}
	p := newTestProvider(t, net)
	f := fetch.New(t.TempDir())
	f.SetTransport(net)
	p.mal = sources.NewMAL(f, malClientID)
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

// Air Gear's AniDB entry lists its special first.
func TestSetAniDBLinksPreferMapping(t *testing.T) {
	for _, c := range []struct{ sources, want string }{{"mal", "MAL series."}, {"ann", "ANN 1."}} {
		t.Run(c.sources, func(t *testing.T) {
			t.Setenv("SUMMARY_SOURCES", c.sources)
			p, _ := linkedProvider(t, []int{3791, 857}, []int{2}, mapping.Entry{MAL: 857, ANN: 1}, withClientID)
			if s := buildLinked(t, p); s.Summary != c.want {
				t.Errorf("summary %q, want %q", s.Summary, c.want)
			}
		})
	}
}

func TestPickMALLink(t *testing.T) {
	tv := func(eps int, date string) malCandidate {
		return malCandidate{anime: sources.MALAnime{MediaType: "tv", Episodes: eps, Details: sources.Details{Date: date}}}
	}
	of := func(typ string) malCandidate { return malCandidate{anime: sources.MALAnime{MediaType: typ}} }
	series := &sources.AniDBAnime{Type: "TV Series", EpisodeCount: 26, StartDate: "2006-04-05"}
	for _, c := range []struct {
		name  string
		a     *sources.AniDBAnime
		cands []malCandidate
		want  int
		fit   bool
	}{
		{"the type fits", series, []malCandidate{of("special"), of("ova"), tv(0, "")}, 2, true},
		{"the nearest episode count", series, []malCandidate{tv(13, ""), tv(25, ""), tv(52, "")}, 1, true},
		{"an unknown count is the farthest", series, []malCandidate{tv(0, "2006-04-05"), tv(80, "")}, 1, true},
		{"then the start date", series, []malCandidate{tv(26, "2007-01-01"), tv(26, "2006-04-05")}, 1, true},
		{"then AniDB's order", series, []malCandidate{of("special"), tv(26, "2006-04-05"), tv(26, "2006-04-05")}, 1, true},
		{"none fits", series, []malCandidate{of("special"), of("movie")}, -1, false},
		{"an AniDB type without a MAL one", &sources.AniDBAnime{Type: "Other"}, []malCandidate{tv(1, ""), of("")}, -1, false},
		{"TV Special takes special", &sources.AniDBAnime{Type: "TV Special"}, []malCandidate{tv(1, ""), of("special")}, 1, true},
		{"TV Special takes tv_special", &sources.AniDBAnime{Type: "TV Special"}, []malCandidate{of("ova"), of("tv_special")}, 1, true},
		{"Web takes ona", &sources.AniDBAnime{Type: "Web"}, []malCandidate{tv(1, ""), of("ona")}, 1, true},
	} {
		if got, fit := pickMALLink(c.a, c.cands); got != c.want || fit != c.fit {
			t.Errorf("%s: picked %d (fits %v), want %d (%v)", c.name, got, fit, c.want, c.fit)
		}
	}
}

func TestSetAniDBMALLookup(t *testing.T) {
	t.Setenv("SUMMARY_SOURCES", "mal")
	links := []int{3791, 857, 900}
	asked := func(net *fakeNet) (n int) {
		for _, id := range links {
			n += net.count(malPath + strconv.Itoa(id))
		}
		return n
	}
	t.Run("several links", func(t *testing.T) {
		p, net := linkedProvider(t, links, nil, mapping.Entry{}, withClientID)
		s := buildLinked(t, p)
		if s.Summary != "MAL series." || !s.Complete {
			t.Errorf("summary %q complete %v, want 857's, complete", s.Summary, s.Complete)
		}
		for _, id := range links {
			if c := net.count(malPath + strconv.Itoa(id)); c != 1 {
				t.Errorf("MAL %d asked %d times, want 1", id, c)
			}
		}
	})
	t.Run("a call fails", func(t *testing.T) {
		p, _ := linkedProvider(t, []int{3791, 857, unreachable}, nil, mapping.Entry{}, withClientID)
		s := buildLinked(t, p)
		if s.Summary != "MAL special." || s.Complete {
			t.Errorf("summary %q complete %v, want AniDB's first link's, incomplete", s.Summary, s.Complete)
		}
	})
	t.Run("a later link 404", func(t *testing.T) {
		p, _ := linkedProvider(t, []int{3791, 857, gone1}, nil, mapping.Entry{}, withClientID)
		if s := buildLinked(t, p); s.Summary != "MAL series." || !s.Complete {
			t.Errorf("summary %q complete %v, want 857's, complete", s.Summary, s.Complete)
		}
	})
	t.Run("the first link 404", func(t *testing.T) {
		p, _ := linkedProvider(t, []int{gone1, 3791, 857}, nil, mapping.Entry{}, withClientID)
		if s := buildLinked(t, p); s.Summary != "MAL series." || !s.Complete {
			t.Errorf("summary %q complete %v, want 857's, complete", s.Summary, s.Complete)
		}
	})
	t.Run("every link 404", func(t *testing.T) {
		p, _ := linkedProvider(t, []int{gone1, gone2}, nil, mapping.Entry{}, withClientID)
		if s := buildLinked(t, p); s.Summary != "" || !s.Complete {
			t.Errorf("summary %q complete %v, want none, complete", s.Summary, s.Complete)
		}
	})
	t.Run("no client id", func(t *testing.T) {
		p, net := linkedProvider(t, links, nil, mapping.Entry{}, noClientID)
		buildLinked(t, p)
		if n := asked(net); n != 0 {
			t.Errorf("MAL asked %d times, want none", n)
		}
	})
	t.Run("one link", func(t *testing.T) {
		p, net := linkedProvider(t, []int{857}, nil, mapping.Entry{}, withClientID)
		if s := buildLinked(t, p); s.Summary != "MAL series." {
			t.Errorf("summary %q, want 857's", s.Summary)
		}
		if n := asked(net); n != 1 {
			t.Errorf("MAL asked %d times, want 1", n)
		}
	})
}

func TestReportMALPick(t *testing.T) {
	t.Setenv("SUMMARY_SOURCES", "mal")
	for _, c := range []struct {
		name   string
		links  []int
		entry  mapping.Entry
		client string
		want   string
	}{
		{"mapping", []int{3791, 857, 900}, mapping.Entry{MAL: 900}, withClientID, "900: mapping"},
		{"only link", []int{857}, mapping.Entry{}, withClientID, "857: AniDB's only link"},
		{"type match", []int{3791, 857, 900}, mapping.Entry{}, withClientID, "857: type match among 3"},
		{"type match past a 404", []int{3791, gone1, 857}, mapping.Entry{}, withClientID, "857: type match among 2"},
		{"no type fit", []int{3791, gone1}, mapping.Entry{}, withClientID, "3791: first link that answered (no type fit)"},
		{"MAL failed", []int{3791, 857, unreachable}, mapping.Entry{}, withClientID, "3791: AniDB's first link (MAL failed)"},
		{"no client id", []int{3791, 857}, mapping.Entry{}, noClientID, "3791: AniDB's first link (no MAL client id)"},
		{"every link 404", []int{gone1, gone2}, mapping.Entry{}, withClientID, "none (every link 404)"},
		{"a 404 then a failure", []int{gone1, 3791, unreachable}, mapping.Entry{}, withClientID, "none (MAL failed)"},
		{"a 404 then no type fit", []int{gone1, 3791}, mapping.Entry{}, withClientID, "3791: first link that answered (no type fit)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, _ := linkedProvider(t, c.links, nil, c.entry, c.client)
			store, dir, serve := reportsOn(t, p)
			serve("GET", "/anidb/library/metadata/anidb-100", "")
			store.Flush()
			var doc report.ShowDoc
			readJSON(t, filepath.Join(dir, "data", "anidb-100.json"), &doc)
			var notes []string
			for _, sp := range doc.Builds[0].Trace {
				if sp.Label == "MyAnimeList entry" {
					notes = append(notes, sp.Note)
				}
			}
			if len(notes) != 1 || notes[0] != c.want {
				t.Errorf("MyAnimeList entry rows %q, want one: %q", notes, c.want)
			}
		})
	}
}

func TestSetAniDBNoMALReadNoLookup(t *testing.T) {
	for _, v := range []string{"SUMMARY_SOURCES", "POSTER_SOURCES", "GENRE_SOURCES", "STUDIO_SOURCES", "RATING_SOURCES", "DATE_SOURCES"} {
		t.Setenv(v, "anidb")
	}
	p, net := linkedProvider(t, []int{3791, 857, 900}, nil, mapping.Entry{}, withClientID)
	buildLinked(t, p)
	for _, id := range []int{3791, 857, 900} {
		if c := net.count(malPath + strconv.Itoa(id)); c != 0 {
			t.Errorf("MAL %d asked %d times, want none", id, c)
		}
	}
}
