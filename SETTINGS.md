<div align="center">

<a href="README.md"><img src="assets/logo.png" alt="Kizuna logo" width="72"></a>

# Kizuna · Settings

**Every setting, its default, and what it changes.**

[Home](README.md) &nbsp;·&nbsp; [Setup](SETUP.md) &nbsp;·&nbsp; [Guide](GUIDE.md) &nbsp;·&nbsp; **Settings** &nbsp;·&nbsp; [Mapping](MAPPING.md) &nbsp;·&nbsp; [Migration](MIGRATION.md)

<sub>Settings: [Keys](#-accounts--keys) · [Matching](#-matching--titles) · [Sources](#-sources-per-field) · [Openings](#-opening-and-ending-titles) · [Logging](#-logging) · [Cache](#-storage--cache) · [Server](#%EF%B8%8F-server) · [Access](#%EF%B8%8F-access)</sub>

<sub>More: [The settings file](#-where-settings-go) · [How sources are used](#-how-sources-are-used) · [Cache cleanup](#-cache-cleanup) · [Wrong values](#%EF%B8%8F-when-a-value-is-wrong)</sub>

</div>

---

## 📄 Where settings go

Settings go in `kizuna.env` in the data folder and apply to every library. You add the file in
[SETUP step 2](SETUP.md#-2-run-kizuna).
[`.env.sample`](.env.sample) lists them all with their defaults.

- **One `NAME=value` per line, names in upper case.** Other names are ignored, with a warning.
- **A `#` after a space starts a comment.** Quote a value to keep it exactly as written.
- **To keep the file elsewhere,** set `KIZUNA_CONFIG=/path/to/file` in the environment. Kizuna won't start if that
  file is missing.

---

## ⚙️ All settings

> [!WARNING]
> - **`PLEX_TOKEN` gives full access to your Plex server.** [Keep the settings file private](SETUP.md#changing-settings).
> - **In Docker, leave `PORT`, `LISTEN`, and `DATA_DIR` alone.** Change the host side of the port mapping and volume.
> - **`ALLOW_FROM=any` lets every address use Kizuna,** which has no login.

### 🔑 Accounts & keys

[SETUP step 1](SETUP.md#-1-get-your-keys) says where to get each key. A source with no key set is off, and so is a [mode](README.md#%EF%B8%8F-modes) that needs it.

| Variable | Default | What it does |
|---|---|---|
| `ANIDB_CLIENT` | – | Your registered AniDB client name. Needed for `/anidb` |
| `ANIDB_CLIENTVER` | `1` | The client version you registered |
| `TVDB_API_KEY` | – | TheTVDB v4 key. Needed for `/tvdb` |
| `TVDB_PIN` | – | TheTVDB subscriber PIN. Only for a user-supported v4 key |
| `TVDB_LEGACY_API_KEY` | – | An older TheTVDB key. Used when `TVDB_API_KEY` is empty or rejected |
| `TMDB_API_KEY` | – | TheMovieDb v3 key |
| `MAL_CLIENT_ID` | – | MyAnimeList Client ID |
| `PLEX_TOKEN` | – | The server owner's [Plex token](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/) ([where it goes](SECURITY.md#-your-data)). Turns on the [`plex` source](GUIDE.md#-plex-as-a-source) and, with `PLEX_URL`, the [opening and ending titles](#-opening-and-ending-titles) |

### 🎯 Matching & titles

| Variable | Default | What it does |
|---|---|---|
| `MIN_SCORE` | `80` | Lowest title-search score for a match, 0–100. Plex's **Fix Match** list ignores it |
| `AUTO_DEFAULT` | `anidb` | `anidb` or `tvdb`: the mode `/auto` uses for a show with no AniDB or TVDB tag or GUID. If that mode is off, `/auto` uses the other |
| `TITLE_LANGS` | `main,x-jat,en` | Show title language order: `main` (AniDB's main title), then AniDB codes such as `x-jat` (romaji), `en`, and `ja` |
| `TITLE_OFFICIAL_ONLY` | `false` | `true`: only AniDB's main and official titles, never synonyms |
| `ORIGINAL_TITLE_LANGS` | `ja` | Language order for Plex's **Original Title**, left empty when it equals the title. `none` turns it off |
| `EPISODE_LANGS` | `en,x-jat` | AniDB episode title language order |

### 🔀 Sources per field

Each list names the sources to ask, in order: `anidb`, `tvdb`, `tmdb`, `mal`, `plex`, or `ann`, as the field allows.
The first with a value wins. `none` turns the field off. A source listed nowhere gives nothing, even with its key set.

| Variable | Default | What it does |
|---|---|---|
| `TITLE_SOURCES` | `anidb,tvdb,tmdb,plex,ann` | Show title. AniDB's follows `TITLE_LANGS` |
| `SUMMARY_SOURCES` | `anidb,tvdb,tmdb,mal,plex,ann` | Summary |
| `GENRE_SOURCES` | `anidb,tvdb,tmdb,mal,plex,ann` | Genres |
| `CAST_SOURCES` | `anidb,tvdb,tmdb,plex,ann` | Voice actors and characters. ANN's Japanese cast has no photos |
| `CAST_PHOTOS_FROM_PLEX` | `false` | `true`: cast photos come from Plex's cast for the show, where Plex has the person. Needs `PLEX_TOKEN`. Refresh existing shows |
| `CREW_SOURCES` | `anidb,tvdb,tmdb,plex,ann` | The show's directors and writers. Episodes have [their own list](#episode-directors-and-writers) |
| `STUDIO_SOURCES` | `anidb,tvdb,tmdb,mal,plex,ann` | Studio |
| `DATE_SOURCES` | `anidb,tvdb,tmdb,mal,plex,ann` | First aired or release date |
| `RATING_SOURCES` | `anidb,tvdb,tmdb,mal,plex,ann` | Content rating. AniDB marks only 18+, as `X`. MyAnimeList uses US ratings |
| `RATING_COUNTRY` | `US` | Rating country order, such as `DE` or `GB,US`. Non-US ratings show as `de/12` |
| `SCORE_SOURCES` | `tmdb,imdb` | Audience score out of 10 on the details page of shows and episodes. Each listed source shows its own. `tmdb`, `imdb` ([IMDb scores](#imdb-scores)), or `none` |
| `POSTER_SOURCES` | `tvdb,tmdb,anidb,mal,plex,ann` | Posters |
| `BACKGROUND_SOURCES` | `tvdb,tmdb,plex` | Backgrounds |
| `LOGO_SOURCES` | `tvdb,tmdb,plex` | Clear logos |
| `ART_ALL_SOURCES` | `false` | `true`: art from every listed source to pick in Plex's **Edit** dialog. `false`: only the first source with any |
| `SEASON_ART_FALLBACK` | `true` | `true`: a season with no art of a kind gets the same source's series art. `false`: it gets the next source's season art. See [Season art](#season-art) |
| `EPISODE_TITLES` | `anidb,tvdb,tmdb,plex` | Episode titles. A real title beats a placeholder such as *Episode 12*. `tvdb,tmdb,anidb` puts TheTVDB's English titles first |
| `EPISODE_FILL_SOURCES` | `tvdb,plex` | `/anidb` only: episode thumbnails, and the summaries, dates, and runtimes AniDB lacks. `tvdb`, `plex`, or `none` |
| `EPISODE_CREW_SOURCES` | `tvdb,tmdb,plex` | [Episode directors, writers, and producers](#episode-directors-and-writers), with photos. `tvdb`, `tmdb`, `plex`, or `none` |
| `CREW_PHOTOS_FROM_PLEX` | `false` | `true`: episode crew photos come from Plex first, then `EPISODE_CREW_SOURCES`. Needs `PLEX_TOKEN` and an `EPISODE_CREW_SOURCES` other than `none`. Refresh existing shows |

#### IMDb scores

`imdb` needs no key. Kizuna downloads about 65 MB at first, and again on days IMDb's data changes.

- **Shows and episodes** get IMDb's score of the same show or episode. An episode Kizuna can't pair safely gets
  none: [correct that](MAPPING.md#-imdb-episode-scores).
- **A show added before the first download ends** gets its IMDb score when you refresh it.
- **Plex's library lists** show no score for Kizuna's shows. The details page does.
- **A long show's first scan** can leave some episodes without an IMDb score. Refresh the show a few minutes later.

Information courtesy of IMDb (https://www.imdb.com). Used with permission.

### 🎵 Opening and ending titles

`PLEX_URL` and `PLEX_TOKEN` give Plex's opening and ending extras readable titles, such as *Opening 1* for `OP1`.
[Readable titles](GUIDE.md#readable-titles) shows more examples.

| Variable | Default | What it does |
|---|---|---|
| `PLEX_URL` | – | Plex's address as Kizuna reaches it, `http://` or `https://`, nothing after the port: `http://192.168.1.10:32400`, or `http://plex:32400` on a shared Docker network |
| `PLEX_TLS_NAME` | – | Lets Kizuna set the opening and ending titles when Plex's certificate doesn't name the host of an `https://` `PLEX_URL`, as with an IP. Needed for that when Plex's **Secure connections** is **Required**. One host name from the certificate, such as `plex.example.com` or `192-168-1-10.<hash>.plex.direct`, with no `https://`, port, IP address, or `*`. Needs `PLEX_URL` |
| `PLEX_TOKEN` | – | See [Accounts & keys](#-accounts--keys) |

> [!TIP]
> In Docker, an `extra_hosts` line pointing the certificate's name at the server's IP replaces `PLEX_TLS_NAME`.

### 📝 Logging

| Variable | Default | What it does |
|---|---|---|
| `LOG_LEVEL` | `info` | `info` or `debug` ([what each logs](GUIDE.md#-logs)) |
| `LOG_RETENTION_DAYS` | `7` | Days of old log files kept. `0` keeps them forever |
| `TZ` | UTC (image) · system time zone (binary) | Time zone for log timestamps, such as `Europe/London` |
| `MATCH_REPORTS` | `false` | `true`: a [match report](GUIDE.md#-match-reports) per show in `reports/` in the data folder |

### 💾 Storage & cache

| Variable | Default | What it does |
|---|---|---|
| `CACHE_MIN_FREE` | `1GB` | Below this much free disk space, Kizuna deletes the oldest cache files ([cleanup](#-cache-cleanup)). `0` never cleans up |
| `CACHE_FREE_TARGET` | `2GB` | Free space the cleanup stops at, at least `CACHE_MIN_FREE`. Sizes such as `500MB`, `2GB`, or `1.5TB`. A plain number is MB |
| `UMASK` | `022` (image) · the system's (binary) | Permissions of new files and folders: three or four octal digits, with `0` as the owner digit. `022` or `0022` gives files `644` and folders `755`. `002` gives `664` and `775`. Change existing ones by hand. Not on Windows |

### 🖥️ Server

Change these only when you run the binary or use host networking.

| Variable | Default | What it does |
|---|---|---|
| `PORT` | `32600` | Port Kizuna listens on |
| `LISTEN` | – | Full listen address, such as `127.0.0.1:32600` for local connections only. Overrides `PORT` |
| `DATA_DIR` | `/data` (image) · `./data` (binary) | Where the cache, logs, match reports, and mapping corrections go. Set in `kizuna.env`, it doesn't move that file: use `KIZUNA_CONFIG` |

### 🛡️ Access

Kizuna refuses anyone these two settings don't allow, and logs which to change.
[How Kizuna is protected](SECURITY.md#%EF%B8%8F-how-kizuna-is-protected) says why. The defaults fit Plex and Kizuna
on one LAN, Docker host, or Tailscale network.

| Variable | Default | What it does |
|---|---|---|
| `ALLOW_FROM` | `private` | Addresses that may use Kizuna, comma-separated: `private` (home and Docker networks, Tailscale), IPs such as `192.168.1.10`, networks such as `192.168.1.0/24`, or `any`. The machine itself is always allowed |
| `ALLOWED_HOSTS` | – | Extra names Kizuna may be reached by: `kizuna.example.com`, or `.example.com` or `*.example.com` for every name under it. `any` or `*` turns the check off. Always allowed: IP addresses, `localhost`, one-word names, and names ending in `.local`, `.lan`, `.home`, `.home.arpa`, `.internal`, or `.localdomain` |

---

## 📖 How sources are used

### Which source answers

| Field | AniDB | TheTVDB | TheMovieDb | MyAnimeList | Plex | ANN |
|---|:-:|:-:|:-:|:-:|:-:|:-:|
| Title | ⭐ | ✅ | ✅ | | ✅ | ✅ |
| Summary | ⭐ | ✅ | ✅ | ✅ | ✅ | ✅ |
| Genres | ⭐ | ✅ | ✅ | ✅ | ✅ | ✅ |
| Cast | ⭐ | ✅ | ✅ | | ✅ | ✅ |
| Crew | ⭐ | ✅¹ | ✅ | | ✅ | ✅ |
| Studio | ⭐ | ✅¹ | ✅ | ✅ | ✅ | ✅ |
| Content rating | ⭐ | ✅² | ✅ | ✅ | ✅ | ✅ |
| Date | ⭐ | ✅ | ✅ | ✅ | ✅ | ✅ |
| Poster | ✅ | ⭐ | ✅ | ✅ | ✅ | ✅ |
| Background, logo | | ⭐³ | ✅ | | ✅ | |
| Episode list, `/tvdb` | | ⭐ only | | | | |
| Episode titles | ⭐ | ✅ | ✅ | | ✅ | |
| Episode thumbnails, `/anidb` | | ⭐ | | | ✅ | |
| Episode directors, writers | | ⭐ | ✅ | | ✅ | |
| Episode producers | | ⭐¹ | | | ✅ | |
| Audience score of shows and episodes. IMDb gives its own: [IMDb scores](#imdb-scores) | | | ✅ | | | |

<sub>⭐ first by default &nbsp;·&nbsp; ✅ can be used &nbsp;·&nbsp; with a legacy TheTVDB key: ¹ none, ² US rating
only, ³ backgrounds only, no logos. A legacy key also gives no season summaries or season backgrounds, and
episodes get the series' runtime</sub>

> [!NOTE]
> **A list whose sources are all off leaves its field empty.** If you set that list, Kizuna warns at startup. `none`
> keeps it empty without a warning.

### Later entries in `/anidb`

TheTVDB, TheMovieDb, and Plex describe a whole series, so in `/anidb` their data goes only to the entry that starts
it. Later entries take the next source.

| `/anidb` show | TheTVDB and TheMovieDb give its… |
|---|---|
| **First entry**: *Shingeki no Kyojin* | title, summary, genres, cast, crew, studio, rating, date, and audience score |
| **Later entry**: *Shingeki no Kyojin Season 2* | its season's summary, when the [id mapping](README.md#-id-mapping) gives one. No show score, but episode scores. IMDb's show score only if IMDb lists the season as a title |
| **Movie or OVA** among the series' specials | TheMovieDb's movie data only, if it has the movie |

[Which entry starts a series](MAPPING.md#-how-episodes-are-paired) follows the mapping, per site.

### Episode directors and writers

Directors, writers, and producers each come from the first source in `EPISODE_CREW_SOURCES` that has them. At
most 5 producers per episode.

**Photos** come from the first listed source with one, from any episode of the series. A person keeps the newest
photo they had, on every show. [`CREW_PHOTOS_FROM_PLEX=true`](#-sources-per-field) puts Plex's first.

With a v4 TheTVDB key, a long show's first scan can leave some episodes without their crew or
[IMDb score](#imdb-scores) for a few minutes. Refresh the show later. While IMDb scores are on, taking `tvdb` out
of `EPISODE_CREW_SOURCES` doesn't shorten those minutes.

### Image languages

- **TheMovieDb:** English, Japanese, or text-free art only.
- **TheTVDB:** those languages first, best rated first, then the others. Clear logos: English or text-free only.
- **Banners** aren't used: Plex has no place for them.

### Season art

A show and its seasons get the art of the season they stand for, where the site has it. AniDB, MyAnimeList, and ANN
have one poster per entry.

| Plex item | TheTVDB and TheMovieDb art of |
|---|---|
| `/anidb` show that starts its series | the series, then season 1 |
| `/anidb` show, a later entry: *Shingeki no Kyojin Season 3* | the season the [id mapping](MAPPING.md) puts it in |
| `/anidb` show, a movie or special among the series' specials | season 0. TheMovieDb: the movie's own art |
| `/anidb` show in absolute order, or not mapped to a season | the series |
| `/anidb` *Season 1* · *Specials* | the entry's season, as above · season 0 |
| `/tvdb` show | the series |
| `/tvdb` *Season N* · *Specials* | TheTVDB's season N · season 0. TheMovieDb's season with the same episodes, else its series |

With `ART_ALL_SOURCES=true`, each source gives its season's art, then its series' art if `SEASON_ART_FALLBACK` is on,
before the next source.

---

## 🧹 Cache cleanup

| Source | A change there shows in Plex after at most |
|---|---|
| AniDB | 6 days ([AniDB fair use](GUIDE.md#-anidb-fair-use)) |
| TheTVDB · TheMovieDb · Plex · Anime News Network | 7 days, 2 for episode lists |
| MyAnimeList | 30 days |
| IMDb's scores · AniDB's title list · the mapping lists | 1 day |

- **A show that ended 60 or more days ago:** 40 days, except for the last row.
- **A new TheTVDB season** shows when Plex first scans a file in it, if TheTVDB lists it by then.
- **If the cleanup can't free `CACHE_FREE_TARGET`,** something else is filling the disk. Kizuna logs a warning.

> [!TIP]
> **Want to start the [episode crew photos](#episode-directors-and-writers) over?** Stop Kizuna, delete
> `crew-photos.json` in the data folder, and start it again. The cleanup never touches it.

## ⚠️ When a value is wrong

Kizuna warns at startup, quoting the value:

| You set | Kizuna |
|---|---|
| a variable to nothing | uses the default. For a key, its source is off |
| a source the field doesn't allow, or a typo such as `TITLE_SOURCES=anidb,tvbd` | drops it. A list with nothing left uses the default |
| an unreadable or out-of-range value, such as `TITLE_OFFICIAL_ONLY=yes` or `MIN_SCORE=150` | uses the default. On/off settings take `true` or `false`, and sizes take `MB`, `GB`, or `TB` |
| a bad `TZ` | keeps the default time zone |
| a bad `UMASK`, or any `UMASK` on Windows | uses the system's permissions |
| a bad `ALLOW_FROM` or `ALLOWED_HOSTS` entry | ignores it. An `ALLOW_FROM` with nothing valid left is `private` |
| a bad `PLEX_URL` or `PLEX_TLS_NAME` | keeps the opening and ending titles as Plex names them |
| an unknown language or country code | no warning. The next one is used |
| neither `ANIDB_CLIENT` nor a TheTVDB key, or a port already in use | **doesn't start** ([troubleshooting](SETUP.md#kizuna-doesnt-start)) |
| anything but letters, digits, and `-` `.` `_` `~` in `ANIDB_CLIENT`, `TMDB_API_KEY`, `MAL_CLIENT_ID`, or `PLEX_TOKEN`, or, with `ANIDB_CLIENT` set, an `ANIDB_CLIENTVER` that isn't a whole number | **doesn't start**, naming the setting, not the value |
