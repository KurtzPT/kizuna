package sources

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Plex's answers about a show (its record, pictures, season list and
// episode pages) live by the show's phase: cached 10 days ago, a finished
// show's cost no request and an airing show's are asked again; 41 days old,
// both are asked. The match is an id lookup and keeps its 30 days either way.
func TestPlexAnswersTakeThePhase(t *testing.T) {
	ctx := context.Background()
	r := PlexSeries(424536)
	reads := map[string]func(p *Plex, ph Phase) error{
		"Show":     func(p *Plex, ph Phase) error { _, err := p.Show(ctx, r, ph); return err },
		"Images":   func(p *Plex, ph Phase) error { _, err := p.Images(ctx, r, ph); return err },
		"Seasons":  func(p *Plex, ph Phase) error { _, err := p.Seasons(ctx, r, ph); return err },
		"Episodes": func(p *Plex, ph Phase) error { _, err := p.Episodes(ctx, r, ph); return err },
	}
	for name, read := range reads {
		for _, c := range []struct {
			ph    Phase
			age   int // days
			asked bool
		}{
			{Finished, 10, false},
			{Airing, 10, true},
			{Finished, 41, true},
			{Airing, 41, true},
		} {
			t.Run(fmt.Sprintf("%s, %v, %d days", name, c.ph, c.age), func(t *testing.T) {
				answers := frieren()
				// the fixture's season 1 says it has more episodes than it lists: a page that 404s and is never cached
				answers["GET /library/metadata/"+frierenS1+"/children"] = `200 {"MediaContainer":{"totalSize":1,"Metadata":[{"index":1,"title":"One"}]}}`
				p, n, dir := newPlexTest(t, answers)
				if err := read(p, c.ph); err != nil {
					t.Fatal(err)
				}
				first := len(n.requests()) - n.count("POST", "/library/metadata/matches") // what the read asks besides the match
				if first < 1 {
					t.Fatal("the first read asked nothing")
				}
				backdateAll(t, dir, time.Duration(c.age)*day)
				before := len(n.requests())
				matches := n.count("POST", "/library/metadata/matches")
				if err := read(p, c.ph); err != nil {
					t.Fatal(err)
				}
				asked := len(n.requests()) - before - (n.count("POST", "/library/metadata/matches") - matches)
				want := 0
				if c.asked {
					want = first
				}
				if asked != want {
					t.Errorf("%d requests in the second read, want %d", asked, want)
				}
				// the match keeps its 30 days at 10 days old, whatever the phase
				if again := n.count("POST", "/library/metadata/matches") - matches; (again == 1) != (c.age > 30) {
					t.Errorf("match asked again %d times at %d days old", again, c.age)
				}
			})
		}
	}
}
