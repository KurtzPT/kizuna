package sources

import (
	"testing"
	"time"
)

func TestPhaseAt(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	day := func(s string) time.Time {
		d, ok := LastDay(s)
		if !ok {
			t.Fatalf("LastDay(%q) unreadable", s)
		}
		return d
	}
	for _, c := range []struct {
		name string
		last time.Time
		want Phase
	}{
		{"60 days and 12 h ago", day("2026-09-16"), Finished},
		{"59 days and 12 h ago", day("2026-09-17"), Airing},
		{"years ago", day("1999-10-20"), Finished},
		{"still to come", day("2026-12-24"), Airing},
		{"exactly 60 days ago", now.Add(-endedFor), Finished},
		{"no date", time.Time{}, Airing},
	} {
		if got := PhaseAt(c.last, now); got != c.want {
			t.Errorf("%s: PhaseAt = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLife(t *testing.T) {
	const short = 6 * 24 * time.Hour
	var unset Phase
	if got := unset.Life(short, "anidb/anime/1.xml"); got != short {
		t.Errorf("an unset Phase's Life = %v, want the short %v", got, short)
	}
	seen := map[time.Duration]bool{}
	for _, key := range []string{"anidb/anime/1.xml", "anidb/anime/2.xml", "tvdb/series/1.json", ""} {
		got := Finished.Life(short, key)
		if got < finishedLife || got >= finishedLife+lifeStagger {
			t.Errorf("Finished.Life(%q) = %v, want in [%v, %v)", key, got, finishedLife, finishedLife+lifeStagger)
		}
		if got%time.Second != 0 {
			t.Errorf("Finished.Life(%q) = %v, want whole seconds", key, got)
		}
		if again := Finished.Life(short, key); again != got {
			t.Errorf("Finished.Life(%q) = %v, then %v", key, got, again)
		}
		seen[got] = true
	}
	if len(seen) < 2 {
		t.Errorf("Finished.Life gave %d lives for 4 keys, want them to differ", len(seen))
	}
}

func TestLifeAllocs(t *testing.T) {
	if n := testing.AllocsPerRun(100, func() { _ = Finished.Life(time.Hour, "anidb/anime/1.xml") }); n != 0 {
		t.Errorf("Finished.Life allocates %v times, want 0", n)
	}
}
