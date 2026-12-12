package anidb

import "testing"

func TestPickTitle(t *testing.T) {
	titles := []Title{{"main", "x-jat", "One Piece"}, {"official", "en", "One Piece EN"}, {"official", "ja", "ワンピース"}, {"short", "en", "OP"}}
	cases := map[string][]string{"One Piece": {"main", "en"}, "One Piece EN": {"en", "main"}, "ワンピース": {"ja"}}
	for want, langs := range cases {
		if got := PickTitle(titles, langs, false); got != want {
			t.Errorf("%v: got %q want %q", langs, got, want)
		}
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"Shingeki no Kyojin (2013)": "shingeki no kyojin",
		"Hunter × Hunter [TV]":      "hunter hunter",
		"Pokémon":                   "pokemon",      // é as one rune
		"Pokémon":                  "pokemon",      // e + combining accent (macOS file names)
		"İstanbul":                  "istanbul",     // İ lowercases to i + combining dot
		"Ōkido's “Lab”":            "okidos lab",   // Ō decomposed; apostrophes join
		"Journey`s End":             "journeys end", // AniDB's backtick apostrophe
		"Re:Zero  kara":             "re zero kara", // punctuation and runs of spaces
		"Straße":                    "strasse",
		"́ lone mark":               "lone mark", // a mark with no letter before it
		"ワンピース":                     "ワンピース",     // other scripts stay
		"Love Live! School Idol":    "love live school idol",
	}
	for in, want := range cases {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSearch(t *testing.T) {
	ts := &Titles{byAID: map[int][]Title{1: {{"main", "x-jat", "Shingeki no Kyojin"}}, 2: {{"main", "x-jat", "Shingeki no Kyojin Season 2"}}}}
	ts.SetForTest(ts.byAID)
	got := ts.Search("Shingeki no Kyojin (2013)", 0, 5)
	if len(got) == 0 || got[0].AID != 1 || got[0].Score < 98 {
		t.Fatalf("search: %+v", got)
	}
}

func TestOfficialOnlyAndFind(t *testing.T) {
	titles := []Title{{"main", "x-jat", "Romaji"}, {"syn", "en", "Fan Title"}, {"official", "de", "Deutsch"}, {"official", "ja", "日本語"}}
	if got := PickTitle(titles, []string{"en", "de"}, false); got != "Fan Title" {
		t.Errorf("synonyms allowed: got %q", got)
	}
	if got := PickTitle(titles, []string{"en", "de"}, true); got != "Deutsch" {
		t.Errorf("official only: got %q, want next language", got)
	}
	if got := PickTitle(titles, []string{"en"}, true); got != "Romaji" {
		t.Errorf("official only, nothing listed: got %q, want main", got)
	}
	if got := FindTitle(titles, []string{"ko"}, true); got != "" {
		t.Errorf("find: got %q, want empty", got)
	}
	if got := FindTitle(titles, []string{"x-jat", "ja"}, true); got != "Romaji" {
		t.Errorf("original x-jat: got %q", got)
	}
	// AniDB writes some codes with capitals ("zh-Hans"); settings are lowercase.
	if got := FindTitle([]Title{{"official", "zh-Hans", "中文"}}, []string{"zh-hans"}, true); got != "中文" {
		t.Errorf("zh-Hans: got %q", got)
	}
}

func TestSearchYearPicksRemake(t *testing.T) {
	ts := &Titles{byAID: map[int][]Title{
		1:    {{"main", "x-jat", "Hunter x Hunter"}},
		8074: {{"main", "x-jat", "Hunter x Hunter (2011)"}, {"official", "en", "Hunter x Hunter"}},
	}}
	ts.SetForTest(ts.byAID)
	cases := []struct {
		query string
		year  int
		want  int
	}{
		{"Hunter x Hunter", 0, 1},           // no year: the original (lowest id on a tie)
		{"Hunter x Hunter", 1999, 1},        // a year no title carries changes nothing
		{"Hunter x Hunter", 2011, 8074},     // Plex's year picks the remake
		{"Hunter x Hunter (2011)", 0, 8074}, // so does a year in the title
	}
	for _, c := range cases {
		got := ts.Search(c.query, c.year, 5)
		if len(got) == 0 || got[0].AID != c.want || got[0].Score != 100 {
			t.Errorf("%q year %d: got %+v, want aid %d with 100", c.query, c.year, got, c.want)
		}
	}
}

func TestTitleApostrophes(t *testing.T) {
	titles := []Title{
		{Type: "main", Lang: "x-jat", Text: "Sousou no Frieren"},
		{Type: "official", Lang: "en", Text: "The Journey`s End"},
	}
	if got := FindTitle(titles, []string{"en"}, false); got != "The Journey's End" {
		t.Errorf("FindTitle: %q", got)
	}
	if got := PickTitle([]Title{{Type: "syn", Lang: "en", Text: "Kino`s Journey"}}, []string{"ja"}, true); got != "Kino's Journey" {
		t.Errorf("PickTitle fallback: %q", got)
	}
	if got := CleanSummary("It`s over."); got != "It's over." {
		t.Errorf("CleanSummary: %q", got)
	}
}

// Score rates a name against one anime's titles as Search would.
func TestScore(t *testing.T) {
	titles := []Title{{"main", "x-jat", "One Piece Film Red"}, {"official", "ja", "ONE PIECE FILM RED"}, {"short", "en", "Film Red"}}
	for name, want := range map[string]int{
		"One Piece Film Red":      100,
		"one piece film red":      100, // the same title, another case
		"One Piece - Film Red!":   98,
		"One Piece Film Red (BD)": 98, // a bracketed part goes
		"":                        0,
	} {
		if got := Score(name, titles); got != want {
			t.Errorf("%q: %d, want %d", name, got, want)
		}
	}
	if s := Score("[Group] (1080p) [abc123]", titles); s >= 50 {
		t.Errorf("a name of tags only: %d, want a weak score", s)
	}
	if s := Score("One Piece", titles); s >= 80 {
		t.Errorf("the series' own title: %d, want a weak score", s)
	}
	if s := Score("One Piece Film Gold", titles); s < 70 || s > 97 {
		t.Errorf("a near title: %d, want an edit similarity", s)
	}
}

// The last title of the index is cut like every other: a query equal to it
// after normalizing is the same title (98), not merely a similar one.
func TestSearchLastTitleNormalized(t *testing.T) {
	var ts Titles
	ts.SetForTest(map[int][]Title{1: {{"main", "x-jat", "Re:Zero"}}})
	got := ts.Search("re zero", 0, 5)
	if len(got) != 1 || got[0].AID != 1 || got[0].Score != 98 {
		t.Fatalf("got %+v, want aid 1 with score 98", got)
	}
}

func TestSearchBracketWordsKept(t *testing.T) {
	boruto := map[int][]Title{
		12661: {{"main", "x-jat", "Boruto: Naruto Next Generations"}, {"official", "en", "Boruto: Naruto Next Generations"}},
		17896: {{"main", "x-jat", "Boruto: Naruto Next Generations (Dai Ni Bu)"}, {"official", "en", "Boruto: Naruto Next Generations (Part 2)"}},
	}
	var ts Titles
	ts.SetForTest(boruto)
	for q, want := range map[string]int{
		"Boruto Naruto Next Generations Part 2":    17896,
		"Boruto Naruto Next Generations Dai Ni Bu": 17896,
		"Boruto Naruto Next Generations":           12661,
	} {
		if got := ts.Search(q, 0, 5); len(got) == 0 || got[0].AID != want || got[0].Score != 98 {
			t.Errorf("Search(%q): %+v, want aid %d with 98", q, got, want)
		}
	}
	q := "Boruto Naruto Next Generations Part 2"
	if s2, s1 := Score(q, boruto[17896]), Score(q, boruto[12661]); s2 != 98 || s1 >= s2 {
		t.Errorf("Score(%q): part 2 %d, first series %d; want 98 and lower", q, s2, s1)
	}
}

func TestSearchAllBrackets(t *testing.T) {
	oshi := []Title{{"main", "x-jat", `"Oshi no Ko"`}, {"official", "en", "Oshi no Ko"}, {"official", "ja", "[推しの子]"}, {"syn", "en", "[Oshi No Ko]"}}
	var ts Titles
	ts.SetForTest(map[int][]Title{17449: oshi, 1: {{"main", "x-jat", "Oshi"}}})
	for q, want := range map[string]int{"[Oshi No Ko]": 100, "[oshi no ko]": 100, "[推しの子]": 100, "(Oshi no Ko)": 98, "[Oshi no Ko] (2023)": 98} {
		if got := ts.Search(q, 0, 5); len(got) == 0 || got[0].AID != 17449 || got[0].Score != want {
			t.Errorf("Search(%q): %+v, want aid 17449 with %d", q, got, want)
		}
		if got := Score(q, oshi); got != want {
			t.Errorf("Score(%q): %d, want %d", q, got, want)
		}
	}
}

func TestSearchAllBracketsYear(t *testing.T) {
	var ts Titles
	ts.SetForTest(map[int][]Title{
		17449: {{"main", "x-jat", `"Oshi no Ko"`}, {"syn", "en", "[Oshi No Ko]"}},
		18086: {{"main", "x-jat", `"Oshi no Ko" (2024)`}, {"syn", "en", "[Oshi No Ko] (2024)"}},
	})
	for _, c := range []struct {
		q    string
		year int
		want int
	}{{"[Oshi No Ko]", 0, 17449}, {"[Oshi No Ko]", 2024, 18086}, {"[oshi no ko] (2024)", 0, 18086}} {
		if got := ts.Search(c.q, c.year, 5); len(got) == 0 || got[0].AID != c.want || got[0].Score != 100 {
			t.Errorf("Search(%q, %d): %+v, want aid %d with 100", c.q, c.year, got, c.want)
		}
	}
}

// With no title outside brackets, the year can only be found in the form
// with the bracketed words kept.
func TestSearchOnlyBracketsYear(t *testing.T) {
	var ts Titles
	ts.SetForTest(map[int][]Title{
		17449: {{"official", "ja", "[推しの子]"}},
		18086: {{"official", "ja", "[推しの子] (2024)"}},
	})
	for _, c := range []struct {
		q    string
		year int
		want int
	}{{"[推しの子]", 0, 17449}, {"[推しの子]", 2024, 18086}, {"推しの子", 2024, 18086}, {"[推しの子] (2024)", 0, 18086}} {
		if got := ts.Search(c.q, c.year, 5); len(got) == 0 || got[0].AID != c.want || got[0].Score != 100 {
			t.Errorf("Search(%q, %d): %+v, want aid %d with 100", c.q, c.year, got, c.want)
		}
	}
}
