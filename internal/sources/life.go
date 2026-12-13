package sources

import "time"

// Phase: whether a show still changes. The zero value is Airing, so a
// request that wasn't given one keeps the short life.
type Phase uint8

const (
	Airing Phase = iota
	Finished
)

func (p Phase) String() string {
	if p == Finished {
		return "finished"
	}
	return "airing"
}

// endedFor: a show that ended this long ago is finished, and its data
// rarely changes.
const endedFor = 60 * 24 * time.Hour

const (
	finishedLife = 30 * 24 * time.Hour // a finished show's cached answers, before the stagger
	lifeStagger  = 10 * 24 * time.Hour // added to it, picked by the cache key
)

// PhaseAt: last is the show's end date (AniDB) or its latest dated episode,
// one still to come included (TheTVDB), as LastDay reads it; zero: Airing.
func PhaseAt(last, now time.Time) Phase {
	if last.IsZero() || now.Sub(last) < endedFor {
		return Airing
	}
	return Finished
}

// Life is how long a cached answer stays fresh: short while Airing.
// Finished: finishedLife plus a stagger under lifeStagger, to the second,
// from a hash of the cache key, so a library downloaded in one day doesn't
// expire in one day.
func (p Phase) Life(short time.Duration, key string) time.Duration {
	if p != Finished {
		return short
	}
	h := uint64(14695981039346656037) // FNV-1a, in a loop: hash/fnv would allocate
	for i := 0; i < len(key); i++ {
		h ^= uint64(key[i])
		h *= 1099511628211
	}
	stagger := time.Duration(h%uint64(lifeStagger/time.Second)) * time.Second
	return finishedLife + stagger
}

// LastDay reads a date, such as an end date. Old entries often give only
// "1989" or "1989-03": that is read as the last day it can mean, so a series
// is never taken as finished sooner than it was. Empty or unreadable: false
// (no date: for an end date, not ended).
func LastDay(s string) (time.Time, bool) {
	if s == "" { // most episodes without a date: no parse, and no error to allocate
		return time.Time{}, false
	}
	// Chosen by length, so a full date (the usual case) is parsed once.
	layout, months := "2006-01-02", 0 // months to add; less a day gives the last day it can mean
	switch len(s) {
	case len("2006-01"):
		layout, months = "2006-01", 1
	case len("2006"):
		layout, months = "2006", 12
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return time.Time{}, false
	}
	if months > 0 {
		t = t.AddDate(0, months, -1)
	}
	return t, true
}
