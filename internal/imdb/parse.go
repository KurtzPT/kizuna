package imdb

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"math"
	"strconv"
)

// lines reads the gzipped TSV in r line by line, never the whole file, and
// calls each with the line's tab-separated columns (valid until each
// returns). A line longer than the reader's buffer is skipped. The header is
// no special case: each skips a line it can't parse (episodeRow,
// ratingRow). ctx is checked now and then, as the episode file has millions
// of lines.
func lines(ctx context.Context, r io.Reader, cols int, each func(c [][]byte)) error {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer zr.Close()
	br := bufio.NewReaderSize(zr, 64<<10)
	c := make([][]byte, cols)
	for n := 0; ; n++ {
		if n&0xffff == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		line, err := br.ReadSlice('\n')
		for err == bufio.ErrBufferFull { // too long to be a line of ours: skip the rest of it
			_, err = br.ReadSlice('\n')
			line = nil
		}
		if len(line) > 0 && split(line, c) {
			each(c)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err // a truncated or corrupt file
		}
	}
}

// split fills c with the first len(c) tab-separated columns of line (without
// its line break); false when there are fewer.
func split(line []byte, c [][]byte) bool {
	line = bytes.TrimRight(line, "\r\n")
	for i := range c {
		if i == len(c)-1 {
			c[i], _, _ = bytes.Cut(line, []byte{'\t'})
			return true
		}
		var ok bool
		if c[i], line, ok = bytes.Cut(line, []byte{'\t'}); !ok {
			return false
		}
	}
	return true
}

// number reads a season or episode number: `\N` is -1 (ok), a number is
// itself; anything else is no number (a broken line, or the header).
func number(b []byte) (int, bool) {
	if string(b) == `\N` {
		return -1, true
	}
	n, err := strconv.Atoi(string(b))
	return max(n, -1), err == nil
}

// episodeRow reads a title.episode line: tconst, parentTconst, season,
// episode. ok is false for a line that doesn't parse.
func episodeRow(c [][]byte) (id, parent []byte, season, num int, ok bool) {
	season, ok1 := number(c[2])
	num, ok2 := number(c[3])
	if !ok1 || !ok2 || len(c[0]) == 0 || len(c[1]) == 0 {
		return nil, nil, 0, 0, false
	}
	return c[0], c[1], season, num, true
}

// ratingRow reads a title.ratings line: tconst, averageRating, numVotes.
// score is 0 for a title with no votes (no score); ok is false for a line
// that doesn't parse.
func ratingRow(c [][]byte) (id []byte, score float64, ok bool) {
	rating, err := strconv.ParseFloat(string(c[1]), 64)
	if err != nil || math.IsNaN(rating) || math.IsInf(rating, 0) || len(c[0]) == 0 {
		return nil, 0, false
	}
	votes, err := strconv.Atoi(string(c[2]))
	if err != nil {
		return nil, 0, false
	}
	if votes <= 0 || rating <= 0 {
		return c[0], 0, true
	}
	return c[0], rating, true
}
