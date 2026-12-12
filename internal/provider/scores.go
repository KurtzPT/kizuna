package provider

import (
	"math"
	"slices"
	"strconv"
)

// Audience scores (SCORE_SOURCES): the score TheMovieDb's voters and IMDb's
// give a show and an episode, out of 10. Plex shows one badge per score it
// is sent (Item.Rating). Unlike the field table's lists (fields.go), the
// setting is a set: every listed source that has a score sends it, and none
// takes anything from another.

// The score sources, in the order they are sent: the index of scores.
const (
	scoreTMDB = iota
	scoreIMDb
	scoreSourceCount
)

// scoreNames are the sources' names in SCORE_SOURCES; scoreImages the image
// Plex picks each one's badge by.
var (
	scoreNames  = [scoreSourceCount]string{"tmdb", "imdb"}
	scoreImages = [scoreSourceCount]string{"themoviedb://image.rating", "imdb://image.rating"}
)

// scores are a show's or an episode's, by source (0 = none). A fixed array:
// noting one allocates nothing, with the reports off too.
type scores [scoreSourceCount]float64

// note keeps a source's score, rounded to one decimal. A value outside
// 0 < v <= 10 is no score (a source's blank or broken number).
func (sc *scores) note(src int, v float64) {
	if v > 0 && v <= 10 {
		sc[src] = math.Round(v*10) / 10
	}
}

// takeFrom keeps o's scores where it has one: a movie's episode is the
// movie, so it carries the show's.
func (sc *scores) takeFrom(o scores) {
	for i, v := range o {
		if v > 0 {
			sc[i] = v
		}
	}
}

// ratings are the entries Plex gets, TheMovieDb's first; nil without a
// score.
func (sc scores) ratings() []Rating {
	n := 0
	for _, v := range sc {
		if v > 0 {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]Rating, 0, n)
	for i, v := range sc {
		if v > 0 {
			out = append(out, Rating{Image: scoreImages[i], Type: "audience", Value: v})
		}
	}
	return out
}

// sources names the sources that gave a score, in sending order.
func (sc scores) sources() []string {
	var out []string
	for i, v := range sc {
		if v > 0 {
			out = append(out, scoreNames[i])
		}
	}
	return out
}

// text is source src's score as the match report shows it ("" = none).
func (sc scores) text(src string) string {
	if i := slices.Index(scoreNames[:], src); i >= 0 && sc[i] > 0 {
		return strconv.FormatFloat(sc[i], 'f', 1, 64)
	}
	return ""
}

// scoreWanted: SCORE_SOURCES lists source src.
func (p *Provider) scoreWanted(src int) bool {
	return slices.Contains(p.cfg.ScoreSources, scoreNames[src])
}

// score gives src's score for the show (0 = none) and the lazy value it is
// read from (see title). TheMovieDb's series score describes the whole
// series, so, like its title, it goes only on the entry that starts the
// series there (a movie is its own entry); Plex's follows plexFirst.
func (ss *showSources) score(src int, m *misses) (float64, warmer) {
	switch src {
	case scoreTMDB:
		if ss.first.tmdb {
			return ss.tmdbText.value(m).score, &ss.tmdbText
		}
	case scoreIMDb:
		if ss.plexFirst() {
			return ss.plexShow.value(m).IMDb, &ss.plexShow
		}
	}
	return 0, nil
}

// fillScores sets the show's scores: each listed source's, outside the
// field table's first-source-wins pick (fields.go). It reads each lazy value
// the sources before it in warm fetched ahead, and records one that failed.
func (ss *showSources) fillScores(s *Show) {
	for src := range scoreSourceCount {
		if ss.p.scoreWanted(src) {
			v, _ := ss.score(src, &ss.miss)
			s.scores.note(src, v)
		}
	}
}

// recordScores records the Score row of the match report: every listed
// source was asked, and the ones with a score gave it.
func (ss *showSources) recordScores(sc scores) {
	if ss.rec == nil {
		return
	}
	ss.record("Score", ss.p.cfg.ScoreSources, sc.sources(), true, sc.text)
}
