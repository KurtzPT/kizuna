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

// scoreSource is a score source's place in scores, which is the order the
// scores are sent in.
type scoreSource int

const (
	scoreTMDB scoreSource = iota
	scoreIMDb
	scoreSourceCount
)

// noScore: a list whose scores aren't wanted (SCORE_SOURCES doesn't list
// its source).
const noScore scoreSource = -1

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
func (sc *scores) note(src scoreSource, v float64) {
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
			out = append(out, sc.rating(scoreSource(i)))
		}
	}
	return out
}

func (sc scores) rating(src scoreSource) Rating {
	return Rating{Image: scoreImages[src], Type: "audience", Value: sc[src]}
}

// audience is the item's audienceRating: IMDb's, else TheMovieDb's (the
// zero Rating without a score). Plex Media Server 1.43.6 doesn't store it
// from a custom provider; it is sent for a Plex that does.
func (sc scores) audience() Rating {
	for _, src := range [...]scoreSource{scoreIMDb, scoreTMDB} {
		if sc[src] > 0 {
			return sc.rating(src)
		}
	}
	return Rating{}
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

func (p *Provider) scoreWanted(src scoreSource) bool {
	return slices.Contains(p.cfg.ScoreSources, scoreNames[src])
}

// scoreFor is src when SCORE_SOURCES lists it, else noScore: what a list that
// gives scores is told (pairedList.give).
func (p *Provider) scoreFor(src scoreSource) scoreSource {
	if p.scoreWanted(src) {
		return src
	}
	return noScore
}

// score gives src's score for the show (0 = none) and the lazy value it is
// read from (see title; nil when there is nothing to fetch). TheMovieDb's
// series score describes the whole series, so, like its title, it goes only
// on the entry that starts the series there (a movie is its own entry).
func (ss *showSources) score(src scoreSource, m *misses) (float64, warmer) {
	switch src {
	case scoreTMDB:
		if ss.first.tmdb {
			return ss.tmdbText.value(m).score, &ss.tmdbText
		}
	case scoreIMDb:
		return ss.p.imdbIndex().Score(ss.imdbID()), nil // from IMDb's files: nothing to fetch or to fail
	}
	return 0, nil
}

// imdbID is the IMDb title whose score the show gets: its mapping entry's
// (/tvdb: the series' first entry's), "" for none. An IMDb score describes
// one title, like TheMovieDb's: a later /anidb entry with the id of the
// series' first entry gets none, and one with an id of its own (IMDb lists
// that season as a title) gets that title's. A movie, or an entry that is
// on no TheTVDB series, is its own title.
func (ss *showSources) imdbID() string {
	e := ss.p.lists.ByAID(ss.aid)
	if e.IMDB == "" || ss.movie || e.TVDB.ID == 0 || ss.first.tvdb {
		return e.IMDB
	}
	if ss.p.lists.ByAID(ss.p.lists.FirstAID(e.TVDB.ID)).IMDB == e.IMDB {
		return ""
	}
	return e.IMDB
}

// fillScores sets the show's scores. A source whose value failed is recorded
// in ss.miss.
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
	f := fieldOf("Score", ss.p.cfg.ScoreSources, sc.sources(), true, sc.text)
	f.Set = true
	ss.rec.Field(f)
}
