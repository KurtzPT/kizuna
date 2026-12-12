package config

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

func TestSourceList(t *testing.T) {
	t.Setenv("X_SOURCES", " TVDB, foo, anidb, tvdb ")
	if got := sourceList("X_SOURCES", "anidb", "anidb", "tvdb"); !slices.Equal(got, []string{"tvdb", "anidb"}) {
		t.Errorf("got %v", got)
	}
	t.Setenv("X_SOURCES", "none")
	if got := sourceList("X_SOURCES", "anidb", "anidb"); got != nil {
		t.Errorf("none: %v", got)
	}
	if got := sourceList("UNSET_SOURCES", "tmdb,tvdb", "tvdb", "tmdb"); !slices.Equal(got, []string{"tmdb", "tvdb"}) {
		t.Errorf("default: %v", got)
	}
}

// Language codes are lowercased, like the source lists: "EN" is "en".
func TestLangsLowercase(t *testing.T) {
	t.Setenv("TITLE_LANGS", "Main, EN")
	t.Setenv("EPISODE_LANGS", "X-JAT,En")
	t.Setenv("ORIGINAL_TITLE_LANGS", "JA,zh-Hans")
	c := Load()
	if !slices.Equal(c.TitleLangs, []string{"main", "en"}) || !slices.Equal(c.EpisodeLangs, []string{"x-jat", "en"}) ||
		!slices.Equal(c.OriginalTitleLangs, []string{"ja", "zh-hans"}) {
		t.Errorf("title %v, episode %v, original %v", c.TitleLangs, c.EpisodeLangs, c.OriginalTitleLangs)
	}
	t.Setenv("ORIGINAL_TITLE_LANGS", "None")
	if got := Load().OriginalTitleLangs; got != nil {
		t.Errorf("None: %v", got)
	}
}

func TestSize(t *testing.T) {
	cases := map[string]uint64{"": 7, "500": 500 << 20, "500MB": 500 << 20, "2gb": 2 << 30, "1.5 GB": 3 << 29, "1TB": 1 << 40, "0": 0, "lots": 7,
		"inf": 7, "+Inf": 7, "NaN": 7, "-1": 7, "1e30GB": 7, "1048576TB": 1 << 60, "1048577TB": 7}
	for v, want := range cases {
		t.Setenv("X_SIZE", v)
		if got := size("X_SIZE", 7); got != want {
			t.Errorf("%q: got %d, want %d", v, got, want)
		}
	}
}

func TestListenAddr(t *testing.T) {
	cases := []struct{ listen, port, want string }{
		{"", "", ":32600"},                            // default
		{"", "32700", ":32700"},                       // PORT
		{"", "70000", ":32600"},                       // out of range: default
		{"", "abc", ":32600"},                         // not a number: default
		{"127.0.0.1:9000", "32700", "127.0.0.1:9000"}, // LISTEN wins
	}
	for _, c := range cases {
		t.Setenv("LISTEN", c.listen)
		t.Setenv("PORT", c.port)
		if got := listenAddr(); got != c.want {
			t.Errorf("LISTEN=%q PORT=%q: got %q, want %q", c.listen, c.port, got, c.want)
		}
	}
}

// warnings captures what the settings log while f runs.
func warnings(t *testing.T, f func()) string {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	f()
	return buf.String()
}

// A list with no known source left falls back to the default with a
// warning instead of turning the field off.
func TestSourceListWithNothingKnownUsesDefault(t *testing.T) {
	for _, v := range []string{"tvdbb", "foo,bar", ","} {
		t.Setenv("LOGO_SOURCES", v)
		var got []string
		log := warnings(t, func() { got = Load().LogoSources })
		if !slices.Equal(got, []string{"tvdb", "tmdb", "plex"}) {
			t.Errorf("LOGO_SOURCES=%q: %v, want the default", v, got)
		}
		if !strings.Contains(log, "no known source left") {
			t.Errorf("LOGO_SOURCES=%q: no warning in %q", v, log)
		}
	}
}

// Numbers and booleans that can't be read, or are out of range, warn and
// use the default.
func TestBadValuesWarnAndUseDefault(t *testing.T) {
	cases := []struct {
		name, value string
		get         func(Config) any
		want        any
		warns       bool
	}{
		{"MIN_SCORE", "150", func(c Config) any { return c.MinScore }, 80, true},
		{"MIN_SCORE", "-1", func(c Config) any { return c.MinScore }, 80, true},
		{"MIN_SCORE", "high", func(c Config) any { return c.MinScore }, 80, true},
		{"MIN_SCORE", "0", func(c Config) any { return c.MinScore }, 0, false},
		{"MIN_SCORE", "100", func(c Config) any { return c.MinScore }, 100, false},
		{"TITLE_OFFICIAL_ONLY", "yes", func(c Config) any { return c.TitleOfficialOnly }, false, true},
		{"TITLE_OFFICIAL_ONLY", "true", func(c Config) any { return c.TitleOfficialOnly }, true, false},
		{"ART_ALL_SOURCES", "maybe", func(c Config) any { return c.ArtAllSources }, false, true},
		{"SEASON_ART_FALLBACK", "", func(c Config) any { return c.SeasonArtFallback }, true, false},
		{"SEASON_ART_FALLBACK", "false", func(c Config) any { return c.SeasonArtFallback }, false, false},
		{"SEASON_ART_FALLBACK", "no", func(c Config) any { return c.SeasonArtFallback }, true, true},
		{"MATCH_REPORTS", "true", func(c Config) any { return c.MatchReports }, true, false},
		{"MATCH_REPORTS", "on", func(c Config) any { return c.MatchReports }, false, true},
		{"PORT", "70000", func(c Config) any { return c.Listen }, ":32600", true},
	}
	t.Setenv("LISTEN", "") // one set on this machine would win over PORT
	for _, c := range cases {
		t.Setenv(c.name, c.value)
		var got any
		log := warnings(t, func() { got = c.get(Load()) })
		if got != c.want {
			t.Errorf("%s=%s: %v, want %v", c.name, c.value, got, c.want)
		}
		if warned := strings.Contains(log, "setting="+c.name); warned != c.warns {
			t.Errorf("%s=%s: warned %v, want %v (log %q)", c.name, c.value, warned, c.warns, log)
		}
		t.Setenv(c.name, "")
	}
	t.Setenv("LOG_RETENTION_DAYS", "-3")
	var days int
	if log := warnings(t, func() { days = LogRetentionDays() }); days != 7 || !strings.Contains(log, "LOG_RETENTION_DAYS") {
		t.Errorf("LOG_RETENTION_DAYS=-3: %d (log %q), want 7 with a warning", days, log)
	}
}

// A mode works when its episode source is usable: /anidb AniDB, /tvdb
// TheTVDB, /auto either. Kizuna starts when one mode works.
func TestModes(t *testing.T) {
	cases := []struct {
		name              string
		c                 Config
		anidb, tvdb, auto bool
	}{
		{"nothing", Config{}, false, false, false},
		{"TheMovieDb and MAL only add details", Config{TMDBKey: "x", MALClientID: "x"}, false, false, false},
		{"AniDB", Config{AniDBClient: "x"}, true, false, true},
		{"TheTVDB v4", Config{TVDBKey: "x"}, false, true, true},
		{"TheTVDB legacy", Config{TVDBLegacyKey: "x"}, false, true, true},
		{"both", Config{AniDBClient: "x", TVDBKey: "x"}, true, true, true},
	}
	for _, c := range cases {
		got := [3]bool{c.c.ModeOff("anidb") == "", c.c.ModeOff("tvdb") == "", c.c.ModeOff("auto") == ""}
		if got != [3]bool{c.anidb, c.tvdb, c.auto} {
			t.Errorf("%s: anidb, tvdb, auto ready = %v, want %v", c.name, got, [3]bool{c.anidb, c.tvdb, c.auto})
		}
		if err := c.c.CheckModes(); (err == nil) != c.auto {
			t.Errorf("%s: CheckModes %v, want an error only when no mode works", c.name, err)
		}
	}
}

// sourceSettings are the source lists emptyFields checks.
var sourceSettings = []string{"TITLE_SOURCES", "SUMMARY_SOURCES", "POSTER_SOURCES", "BACKGROUND_SOURCES", "LOGO_SOURCES",
	"EPISODE_FILL_SOURCES", "EPISODE_CREW_SOURCES", "EPISODE_TITLES", "GENRE_SOURCES", "CAST_SOURCES", "STUDIO_SOURCES", "CREW_SOURCES",
	"RATING_SOURCES", "DATE_SOURCES", "SCORE_SOURCES"}

// Lists keep their order; sources without a key are skipped, ANN always
// counts. A list with nothing usable left is reported, apart by whether it
// was set or left at its default; "none" isn't.
func TestUsableSources(t *testing.T) {
	unset(t, sourceSettings...)
	t.Setenv("CAST_SOURCES", "anidb,tvdb")
	c := Config{TMDBKey: "x", PosterSources: []string{"tvdb", "ann", "tmdb", "anidb"},
		BackgroundSources: []string{"tvdb"}, LogoSources: nil, CastSources: []string{"anidb", "tvdb"},
		EpisodeFillSources: []string{"tvdb", "mal"}}
	if got := c.UsableOf(c.PosterSources); !slices.Equal(got, []string{"ann", "tmdb"}) {
		t.Errorf("posters: %v", got)
	}
	set, defaults, keys := c.emptyFields()
	if !slices.Equal(set, []string{"CAST_SOURCES"}) || !slices.Equal(defaults, []string{"BACKGROUND_SOURCES", "EPISODE_FILL_SOURCES"}) ||
		!slices.Equal(keys, []string{"TVDB_API_KEY", "MAL_CLIENT_ID"}) {
		t.Errorf("empty fields: set %v, defaults %v, keys %v", set, defaults, keys)
	}
	log := warnings(t, func() { Config{AniDBClient: "x"}.LogModes() })
	for _, want := range []string{"anidb=ready", `tvdb="off: no TVDB_API_KEY`, "only shows with AniDB rules"} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in %q", want, log)
		}
	}
}

// With only ANIDB_CLIENT (a setup CheckModes allows) and every list at its
// default, the lists whose defaults need TheTVDB or TheMovieDb are no
// warning, just one info line naming the keys that would fill them. A list
// the user set to sources without a key is a warning.
func TestLogModesDefaultListsNoWarning(t *testing.T) {
	unset(t, sourceSettings...)
	unset(t, "TVDB_API_KEY", "TVDB_LEGACY_API_KEY", "TMDB_API_KEY", "MAL_CLIENT_ID", "PLEX_TOKEN")
	t.Setenv("ANIDB_CLIENT", "x")
	c := Load()
	log := warnings(t, c.LogModes)
	if strings.Contains(log, "level=WARN") {
		t.Errorf("warning for lists left at their default: %q", log)
	}
	want := `level=INFO msg="these fields stay empty: their default sources need a key" ` +
		`settings="[BACKGROUND_SOURCES LOGO_SOURCES EPISODE_FILL_SOURCES EPISODE_CREW_SOURCES SCORE_SOURCES]" keys="[TVDB_API_KEY TMDB_API_KEY PLEX_TOKEN]"`
	if strings.Count(log, "these fields stay empty") != 1 || !strings.Contains(log, want) {
		t.Errorf("no %q (once) in %q", want, log)
	}

	t.Setenv("LOGO_SOURCES", "tmdb")
	log = warnings(t, Load().LogModes)
	if !strings.Contains(log, `level=WARN msg="no usable source in these lists`) || !strings.Contains(log, "settings=[LOGO_SOURCES]") {
		t.Errorf("LOGO_SOURCES set without a TMDB key: no warning naming it in %q", log)
	}
	if !strings.Contains(log, `settings="[BACKGROUND_SOURCES EPISODE_FILL_SOURCES EPISODE_CREW_SOURCES SCORE_SOURCES]" keys="[TVDB_API_KEY TMDB_API_KEY PLEX_TOKEN]"`) {
		t.Errorf("the defaults' info line: %q", log)
	}
}

// plex comes last in every default list it is in, or right before ann, which
// stays last. It is usable with PLEX_TOKEN alone.
func TestPlexSource(t *testing.T) {
	unset(t, sourceSettings...)
	unset(t, "PLEX_TOKEN", "PLEX_URL")
	c := Load()
	for _, l := range []struct {
		name, want string
		got        []string
	}{
		{"TITLE_SOURCES", "anidb,tvdb,tmdb,plex,ann", c.TitleSources},
		{"SUMMARY_SOURCES", "anidb,tvdb,tmdb,mal,plex,ann", c.SummarySources},
		{"POSTER_SOURCES", "tvdb,tmdb,anidb,mal,plex,ann", c.PosterSources},
		{"BACKGROUND_SOURCES", "tvdb,tmdb,plex", c.BackgroundSources},
		{"LOGO_SOURCES", "tvdb,tmdb,plex", c.LogoSources},
		{"EPISODE_FILL_SOURCES", "tvdb,plex", c.EpisodeFillSources},
		{"EPISODE_CREW_SOURCES", "tvdb,tmdb,plex", c.EpisodeCrewSources},
		{"EPISODE_TITLES", "anidb,tvdb,tmdb,plex", c.EpisodeTitles},
		{"GENRE_SOURCES", "anidb,tvdb,tmdb,mal,plex,ann", c.GenreSources},
		{"CAST_SOURCES", "anidb,tvdb,tmdb,plex,ann", c.CastSources},
		{"STUDIO_SOURCES", "anidb,tvdb,tmdb,mal,plex,ann", c.StudioSources},
		{"CREW_SOURCES", "anidb,tvdb,tmdb,plex,ann", c.CrewSources},
		{"RATING_SOURCES", "anidb,tvdb,tmdb,mal,plex,ann", c.RatingSources},
		{"DATE_SOURCES", "anidb,tvdb,tmdb,mal,plex,ann", c.DateSources},
	} {
		if got := strings.Join(l.got, ","); got != l.want {
			t.Errorf("%s default %q, want %q", l.name, got, l.want)
		}
	}
	t.Setenv("LOGO_SOURCES", "plex,tmdb")
	c = Load()
	if !slices.Equal(c.LogoSources, []string{"plex", "tmdb"}) || c.Usable("plex") || len(c.UsableOf(c.LogoSources)) != 0 {
		t.Errorf("without PLEX_TOKEN: %v usable %v", c.LogoSources, c.UsableOf(c.LogoSources))
	}
	t.Setenv("PLEX_TOKEN", "token")
	c = Load()
	if !c.Usable("plex") || !slices.Equal(c.UsableOf(c.LogoSources), []string{"plex"}) {
		t.Errorf("with PLEX_TOKEN: usable %v", c.UsableOf(c.LogoSources))
	}
}

// PLEX_TLS_NAME is read, so the settings file doesn't report it as unknown.
func TestPlexTLSName(t *testing.T) {
	t.Setenv("PLEX_TLS_NAME", " plex.example.com ")
	if got := Load().PlexTLSName; got != "plex.example.com" || !wasRead("PLEX_TLS_NAME") {
		t.Errorf("PlexTLSName = %q, read %v", got, wasRead("PLEX_TLS_NAME"))
	}
	unset(t, "PLEX_TLS_NAME")
	if got := Load().PlexTLSName; got != "" {
		t.Errorf("unset: PlexTLSName = %q", got)
	}
}

// CAST_PHOTOS_FROM_PLEX and CREW_PHOTOS_FROM_PLEX are off by default and on
// with true, each on its own. On without PLEX_TOKEN each warns once and
// counts as off.
func TestPhotosFromPlex(t *testing.T) {
	for _, name := range []string{"CAST_PHOTOS_FROM_PLEX", "CREW_PHOTOS_FROM_PLEX"} {
		other := "CREW_PHOTOS_FROM_PLEX"
		if name == other {
			other = "CAST_PHOTOS_FROM_PLEX"
		}
		get := func(c Config) (this, that bool) {
			if name == "CAST_PHOTOS_FROM_PLEX" {
				return c.CastPhotosFromPlex, c.CrewPhotosFromPlex
			}
			return c.CrewPhotosFromPlex, c.CastPhotosFromPlex
		}
		for _, c := range []struct {
			value, token string
			want, warns  bool
		}{
			{"", "token", false, false},
			{"true", "token", true, false},
			{"false", "token", false, false},
			{"", "", false, false},
			{"false", "", false, false},
			{"true", "", false, true},
		} {
			t.Setenv(name, c.value)
			t.Setenv(other, "")
			t.Setenv("PLEX_TOKEN", c.token)
			var got, otherGot bool
			log := warnings(t, func() { got, otherGot = get(Load()) })
			if got != c.want || otherGot {
				t.Errorf("%s=%q PLEX_TOKEN=%q: %v (%s %v), want %v (false)", name, c.value, c.token, got, other, otherGot, c.want)
			}
			if n := strings.Count(log, "setting="+name); n != map[bool]int{false: 0, true: 1}[c.warns] {
				t.Errorf("%s=%q PLEX_TOKEN=%q: %d warnings, want %v (log %q)", name, c.value, c.token, n, c.warns, log)
			}
			if strings.Contains(log, "setting="+other) {
				t.Errorf("%s=%q: a warning for %s: %q", name, c.value, other, log)
			}
			if c.warns && !strings.Contains(log, "without PLEX_TOKEN") {
				t.Errorf("the warning doesn't name PLEX_TOKEN: %q", log)
			}
		}
		if !wasRead(name) {
			t.Errorf("%s not marked read: the settings file would call it unknown", name)
		}
	}
}

// EPISODE_CREW_SOURCES: an order of tvdb, tmdb and plex; "none" turns
// episode crew off, a source it doesn't allow is dropped with a warning,
// and a list with none left uses the default.
func TestEpisodeCrewSources(t *testing.T) {
	for _, c := range []struct {
		value, want string
		warns       bool
	}{
		{"", "tvdb,tmdb,plex", false},
		{"tmdb,tvdb", "tmdb,tvdb", false},
		{"PLEX", "plex", false},
		{"none", "", false},
		{"anidb,tmdb", "tmdb", true},
		{"mal", "tvdb,tmdb,plex", true},
	} {
		t.Setenv("EPISODE_CREW_SOURCES", c.value)
		var got []string
		log := warnings(t, func() { got = Load().EpisodeCrewSources })
		if strings.Join(got, ",") != c.want {
			t.Errorf("EPISODE_CREW_SOURCES=%q: %v, want %q", c.value, got, c.want)
		}
		if warned := strings.Contains(log, "setting=EPISODE_CREW_SOURCES"); warned != c.warns {
			t.Errorf("EPISODE_CREW_SOURCES=%q: warned %v, want %v (log %q)", c.value, warned, c.warns, log)
		}
	}
}

// Each source list allows exactly the sources its default names: one of
// them alone is kept without a warning, any other source is dropped with
// one. Every row stores into its own field, and the rows are the lists the
// other tests know.
func TestSourceListsAllowTheirDefault(t *testing.T) {
	unset(t, sourceSettings...)
	var c Config
	rows := c.sourceLists()
	var names []string
	fields := map[*[]string]string{}
	for _, r := range rows {
		names = append(names, r.name)
		if other, ok := fields[r.list]; ok {
			t.Errorf("%s and %s store into the same field", other, r.name)
		}
		fields[r.list] = r.name
	}
	if !slices.Equal(names, sourceSettings) {
		t.Errorf("rows %v, want %v", names, sourceSettings)
	}
	for i, r := range rows {
		loaded := Load()
		def := *loaded.sourceLists()[i].list
		if strings.Join(def, ",") != r.def {
			t.Errorf("%s: unset gives %v, want the default %q", r.name, def, r.def)
		}
		for _, src := range []string{"anidb", "tvdb", "tmdb", "mal", "plex", "ann", "imdb"} {
			t.Setenv(r.name, src)
			var got []string
			log := warnings(t, func() {
				loaded := Load()
				got = *loaded.sourceLists()[i].list
			})
			allowed := slices.Contains(def, src)
			if warned := strings.Contains(log, "setting="+r.name+" "); warned == allowed {
				t.Errorf("%s=%s: warned %v, want %v (log %q)", r.name, src, warned, !allowed, log)
			}
			if allowed && !slices.Equal(got, []string{src}) {
				t.Errorf("%s=%s: %v, want [%s]", r.name, src, got, src)
			}
			if !allowed && !slices.Equal(got, def) {
				t.Errorf("%s=%s: %v, want the default %v", r.name, src, got, def)
			}
		}
		t.Setenv(r.name, "")
	}
}

// The warning for a dropped source names the allowed sources in the
// default's order (POSTER_SOURCES: tvdb first, as in its default).
func TestUnsupportedSourceWarning(t *testing.T) {
	t.Setenv("POSTER_SOURCES", "anidb,foo")
	log := warnings(t, func() { Load() })
	want := ` level=WARN msg="ignoring unsupported source" setting=POSTER_SOURCES source=foo allowed=tvdb,tmdb,anidb,mal,plex,ann` + "\n"
	if !strings.Contains(log, want) {
		t.Errorf("no %q in %q", want, log)
	}
	t.Setenv("TITLE_SOURCES", "mal")
	log = warnings(t, func() { Load() })
	want = ` level=WARN msg="ignoring unsupported source" setting=TITLE_SOURCES source=mal allowed=anidb,tvdb,tmdb,plex,ann` + "\n"
	if !strings.Contains(log, want) {
		t.Errorf("no %q in %q", want, log)
	}
}

// Listed: some source setting names the source, whichever one it is.
func TestListed(t *testing.T) {
	for _, name := range sourceSettings {
		t.Setenv(name, "")
	}
	if c := Load(); !c.Listed("tmdb") || c.Listed("tvbd") {
		t.Errorf("default lists: tmdb listed %v, tvbd listed %v; want true, false", c.Listed("tmdb"), c.Listed("tvbd"))
	}
	for _, name := range sourceSettings {
		t.Setenv(name, "none")
	}
	for _, name := range sourceSettings { // tvdb: every list but the scores' allows it
		if name == "SCORE_SOURCES" {
			continue
		}
		t.Setenv(name, "tvdb")
		c := Load()
		if !c.Listed("tvdb") || c.Listed("tmdb") {
			t.Errorf("only %s=tvdb: tvdb listed %v, tmdb listed %v; want true, false", name, c.Listed("tvdb"), c.Listed("tmdb"))
		}
		t.Setenv(name, "none")
	}
}

// SCORE_SOURCES is a set of tmdb and imdb, on by default: each listed source
// is kept once, in the order written (which means nothing), "none" turns the
// scores off, and a name that is no score source is dropped with a warning.
func TestScoreSources(t *testing.T) {
	for _, c := range []struct {
		value, want string
		warns       bool
	}{
		{"", "tmdb,imdb", false},
		{"imdb,tmdb,imdb", "imdb,tmdb", false},
		{"IMDB", "imdb", false},
		{"none", "", false},
		{"tmdb,tvdb", "tmdb", true},
		{"anidb", "tmdb,imdb", true},
	} {
		t.Setenv("SCORE_SOURCES", c.value)
		var got []string
		log := warnings(t, func() { got = Load().ScoreSources })
		if strings.Join(got, ",") != c.want {
			t.Errorf("SCORE_SOURCES=%q: %v, want %q", c.value, got, c.want)
		}
		if warned := strings.Contains(log, "setting=SCORE_SOURCES"); warned != c.warns {
			t.Errorf("SCORE_SOURCES=%q: warned %v, want %v (log %q)", c.value, warned, c.warns, log)
		}
	}
}

// imdb is IMDb's score as Plex has it: usable with PLEX_TOKEN, and listing it
// lists plex, whatever the other lists say. tmdb is TheMovieDb's key's.
func TestScoreSourcesImdbIsPlex(t *testing.T) {
	unset(t, sourceSettings...)
	unset(t, "PLEX_TOKEN", "TMDB_API_KEY")
	for _, name := range sourceSettings {
		t.Setenv(name, "none")
	}
	if c := Load(); c.Listed("plex") || c.Listed("imdb") {
		t.Errorf("every list none: plex listed %v, imdb listed %v; want false, false", c.Listed("plex"), c.Listed("imdb"))
	}
	t.Setenv("SCORE_SOURCES", "imdb")
	c := Load()
	if !c.Listed("plex") || c.Usable("imdb") || c.Usable("plex") || len(c.UsableOf(c.ScoreSources)) != 0 {
		t.Errorf("imdb listed, no token: plex listed %v, imdb usable %v, usable %v", c.Listed("plex"), c.Usable("imdb"), c.UsableOf(c.ScoreSources))
	}
	set, defaults, keys := c.emptyFields()
	if !slices.Equal(set, []string{"SCORE_SOURCES"}) || len(defaults) != 0 || len(keys) != 0 {
		t.Errorf("imdb alone, no token: set %v, defaults %v, keys %v; want [SCORE_SOURCES] and no more", set, defaults, keys)
	}
	unset(t, "SCORE_SOURCES")
	t.Setenv("SCORE_SOURCES", "tmdb")
	if c := Load(); c.Listed("plex") {
		t.Error("tmdb alone: plex listed")
	}
	// Left at its default, the list names PLEX_TOKEN among the keys that would fill it.
	t.Setenv("SCORE_SOURCES", "")
	for _, name := range sourceSettings {
		if name != "SCORE_SOURCES" {
			t.Setenv(name, "none")
		}
	}
	set, defaults, keys = Load().emptyFields()
	if len(set) != 0 || !slices.Equal(defaults, []string{"SCORE_SOURCES"}) || !slices.Equal(keys, []string{"TMDB_API_KEY", "PLEX_TOKEN"}) {
		t.Errorf("default scores, no keys: set %v, defaults %v, keys %v", set, defaults, keys)
	}
	t.Setenv("PLEX_TOKEN", "token")
	c = Load()
	if !c.Usable("imdb") || !slices.Equal(c.UsableOf(c.ScoreSources), []string{"imdb"}) {
		t.Errorf("with PLEX_TOKEN: imdb usable %v, usable %v", c.Usable("imdb"), c.UsableOf(c.ScoreSources))
	}
	if set, defaults, _ := c.emptyFields(); len(set)+len(defaults) != 0 {
		t.Errorf("with PLEX_TOKEN: empty fields set %v, defaults %v", set, defaults)
	}
}
