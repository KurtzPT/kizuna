package sources

import (
	"context"
	"time"
)

// refetchEvery: how often Refetch lets a series be downloaded again.
// refetchSlack: a cache file's time is its modification time, and the life
// is worked out before the read (a login, earlier pages), so a copy written
// in the minute before the note was downloaded just now anyway. The old copy
// this is for is days old.
const (
	refetchEvery = 24 * time.Hour
	refetchSlack = time.Minute
)

// Refetch says whether series id may be downloaded again now, and notes the
// time if so: at most once a day per series. After a yes, the next read of
// the series record and of the episode list downloads each.
func (t *TVDB) Refetch(id int) bool {
	t.refetchMu.Lock()
	defer t.refetchMu.Unlock()
	now := time.Now()
	for k, at := range t.refetched { // only to bound the map
		if now.Sub(at) >= refetchEvery {
			delete(t.refetched, k)
		}
	}
	if _, ok := t.refetched[id]; ok {
		return false
	}
	t.refetched[id] = now
	return true
}

// refetchedLife is life, capped by the note of series id: every read of the
// series record or the episode list goes through it.
func (t *TVDB) refetchedLife(id int, life time.Duration) time.Duration {
	t.refetchMu.Lock()
	at, ok := t.refetched[id]
	t.refetchMu.Unlock()
	if !ok || time.Since(at) >= refetchEvery {
		return life
	}
	return min(life, time.Since(at)+refetchSlack)
}

// seriesLife is the life of series id's extended record (key), and which API
// the call uses.
func (t *TVDB) seriesLife(ctx context.Context, id int, key string, ph Phase) (life time.Duration, legacy bool) {
	life = t.refetchedLife(id, ph.Life(seriesTTL, key))
	return life, t.useLegacy(ctx, key, life)
}
