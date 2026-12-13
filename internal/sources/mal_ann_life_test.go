package sources

import (
	"context"
	"fmt"
	"testing"
	"time"

	"kizuna/internal/fetch"
)

// ANN's entry lives a week while its show airs and 30 days plus the stagger
// once it is finished. Files backdated by whole days, requests counted on the
// fake transport.
func TestANNAnimeLife(t *testing.T) {
	for _, c := range []struct {
		name  string
		ph    Phase
		age   time.Duration
		asked bool
	}{
		{"airing, 6 days", Airing, 6 * day, false},
		{"airing, 8 days", Airing, 8 * day, true},
		{"finished, 10 days", Finished, 10 * day, false},
		{"finished, 41 days", Finished, 41 * day, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			f := fetch.New(dir)
			n := &tvdbNet{answers: map[string]string{annURL + "13": annSample}}
			f.SetTransport(n)
			ann := NewANN(f)
			f.ThrottleAll(0)
			ctx := context.Background()
			if _, err := ann.Anime(ctx, 13, c.ph); err != nil {
				t.Fatal(err)
			}
			backdateAll(t, dir, c.age)
			if a, err := ann.Anime(ctx, 13, c.ph); err != nil || a.Title != "Cowboy Bebop" {
				t.Fatalf("second call: %+v, %v", a, err)
			}
			want := 1
			if c.asked {
				want = 2
			}
			if got := n.count(annURL + "13"); got != want {
				t.Errorf("asked %d times, want %d", got, want)
			}
		})
	}
}

// MAL's entry keeps its 30 days while the show airs; finished, it gains the
// stagger: kept past 30 days, until the life the key's hash gives.
func TestMALAnimeLife(t *testing.T) {
	url := func(id int) string { return fmt.Sprintf(malURL, id) }
	id := 0
	for i := 1; i < 1000 && id == 0; i++ { // an entry whose stagger is over 2 days
		if Finished.Life(malTTL, fmt.Sprintf("mal/v2-%d-full.json", i)) > malTTL+2*day {
			id = i
		}
	}
	if id == 0 {
		t.Fatal("no id with a stagger over 2 days")
	}
	life := Finished.Life(malTTL, fmt.Sprintf("mal/v2-%d-full.json", id))
	whole := life.Truncate(day) // backdate adds an hour: whole days stay clear of the edge
	for _, c := range []struct {
		name  string
		ph    Phase
		age   time.Duration
		asked bool
	}{
		{"airing, 29 days", Airing, 29 * day, false},
		{"airing, 31 days", Airing, 31 * day, true},
		{"finished, 29 days", Finished, 29 * day, false},
		{"finished, inside its stagger", Finished, whole - day, false},
		{"finished, past its life", Finished, whole + 2*day, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			f := fetch.New(dir)
			n := &tvdbNet{answers: map[string]string{url(id): `{"id":1,"synopsis":"Text.","genres":[],"studios":[]}`}}
			f.SetTransport(n)
			m := NewMAL(f, "client")
			f.ThrottleAll(0)
			ctx := context.Background()
			if _, err := m.Anime(ctx, id, c.ph); err != nil {
				t.Fatal(err)
			}
			backdateAll(t, dir, c.age)
			if a, err := m.Anime(ctx, id, c.ph); err != nil || a.Synopsis != "Text." {
				t.Fatalf("second call: %+v, %v", a, err)
			}
			want := 1
			if c.asked {
				want = 2
			}
			if got := n.count(url(id)); got != want {
				t.Errorf("asked %d times, want %d", got, want)
			}
		})
	}
}
