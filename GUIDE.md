<div align="center">

<a href="README.md"><img src="assets/logo.png" alt="Kizuna logo" width="72"></a>

# Kizuna · Guide

**What Kizuna does with your library once it runs, and what to do when a show looks wrong.**

[Home](README.md) &nbsp;·&nbsp; [Setup](SETUP.md) &nbsp;·&nbsp; **Guide** &nbsp;·&nbsp; [Settings](SETTINGS.md) &nbsp;·&nbsp; [Mapping](MAPPING.md) &nbsp;·&nbsp; [Migration](MIGRATION.md)

<sub>On this page: [Matching](#-matching-in-detail) · [Movies](#-movies-and-specials) · [Plex](#-plex-as-a-source) · [Openings](#-openings-and-endings) · [AniDB](#-anidb-fair-use) · [Logs](#-logs) · [Reports](#-match-reports) · [Problems](#-metadata-problems)</sub>

</div>

---
## 🔍 Matching in detail

Kizuna tries the id tag, then Plex's GUID, then the title, as [how a show is found](README.md#-how-a-show-is-found)
says. These cases are the exceptions:

| Case | What happens |
|---|---|
| Two different id tags, or in `/auto` a tag for a [mode that is off](README.md#%EF%B8%8F-modes) | No match, and a warning. Nothing else is tried |
| A `[tmdb-…]` tag or a `tmdb://` GUID | A TheMovieDb **TV show** id, unless only a movie has that number. If both do, a matching title can pick the movie |
| In `/anidb`, an id with several AniDB entries, such as a TVDB series split by season | The first entry in that site's order, with movies and specials last |
| An *[Unknown Show]* folder, such as `[Oshi no Ko]`, whose brackets Plex drops | The title search uses the folder's name, for every file inside it |
| **Fix Match** on a show | Lists the show its tag or GUID names first, then up to 10 AniDB titles that match the title you type, even below `MIN_SCORE`. Two id tags, or a tag for a mode that is off, don't empty the list |

## 🎬 Movies and specials

TheTVDB often files movies, OVAs, and specials among a series' specials: One Piece Film Red is S00E46 of One Piece.
Kizuna makes each **its own show, in every mode**, with the `/anidb` numbering: the movie is `S01E01`.

| You have | You get |
|---|---|
| a folder tagged `[anidb-16983]` | that movie: **the sure way** |
| a folder tagged `[tmdb-900667]`, the movie's TheMovieDb id | that movie, unless the number is also a TV show ([matching](#-matching-in-detail)) |
| an untagged folder, `One Piece Film Red` | the movie, by its title |
| a folder tagged with the series, `[tvdb-81797]`, or another agent's TheTVDB GUID | the series. A name that clearly names one of its movies gets that movie and the warning `matched to an AniDB entry by name inside a TheTVDB id; may be wrong` |
| `One Piece - S00E46.mkv` in the series' `/tvdb` folder | a special of the series |

<sub>A year in the name, such as `(2022)`, tells close movies apart.</sub>

**Without AniDB details**, such a movie or OVA gets its episodes from TheTVDB's specials.

## 📺 Plex as a source

The source `plex` is what Plex's own *Plex Series* agent shows. In the default source lists, only Anime News Network
comes after `plex`. So `plex` fills what AniDB, TheTVDB, TheMovieDb, and MyAnimeList leave empty: often logos,
backgrounds, cast photos, and episode thumbnails.

- **Turn it on:** set [`PLEX_TOKEN`](SETTINGS.md#-accounts--keys).
- **Prefer it, or turn it off:** move `plex` up in a [source list](SETTINGS.md#-sources-per-field), or take it out.
- **Plex's photos for another source's people:** set [`CAST_PHOTOS_FROM_PLEX=true`](SETTINGS.md#-sources-per-field).
  The cast stays the one `CAST_SOURCES` picks, and each person Plex knows gets Plex's photo. `CREW_PHOTOS_FROM_PLEX=true` does
  the same for the episodes' directors, writers, and producers.
- **Each show needs an id for Plex:** a series needs a TheTVDB id in the [id mapping](README.md#-id-mapping), and a
  movie a TheMovieDb or IMDb id. A show without one gets nothing from Plex.

> [!WARNING]
> **Plex doesn't document this service** and can change or end it at any time. The other sources then fill in.

## 🎵 Openings and endings

Plex Media Server 1.43.5 picks openings and endings by file name alone, before it reads Kizuna's data or a
[`.plexmatch`](MIGRATION.md#-how-it-works) hint:

| The name has, as a separate word | Example | Plex makes the file |
|---|---|---|
| `OP`, `ED`, `OPED`, with or without `NC` | `OP1` `NCED2` `ED_03` `NCOP` | an opening or ending **extra** |
| `Creditless` or `Clean` + `Opening`, `Ending`, `OP`, `ED` | `Creditless Opening` `Clean Ending 2` | an opening or ending **extra** |
| `Opening` or `Ending` alone | `Opening 1` `NCOpening` | ❌ **nothing**: left out of the library |
| the word in small letters | `op1` `ncop` | a normal file, no extra |
| a season and episode | `Show - S00E101.mkv` | an episode: a special with its AniDB title |

The first such word counts, wherever it is: `Show - 05 [ED fix].mkv` becomes an ending extra too.

An **extra** plays from **Extras** on the show's page, with no episode number and nothing from Kizuna. For a
special instead, [name it by its number](MIGRATION.md#openings-and-endings-with-variants).

> [!IMPORTANT]
> Plex adds and renames extras only on **Refresh Metadata**, not on **Scan Library Files**.

### Readable titles

Set [`PLEX_URL` and `PLEX_TOKEN`](SETTINGS.md#-opening-and-ending-titles), then run **Refresh All Metadata** once.
Kizuna renames the matched shows' opening and ending extras in Plex, never your files.

| File | Plex's title | Kizuna's title |
|---|---|---|
| `OP01.mkv` · `OP 1 a.mkv` | `OP01` · `OP 1 a` | **Opening 1** · **Opening 1a** |
| `OP1v2.mkv` | `OP1` | **Opening 1** |
| `NCED2.mkv` · `Clean Ending 2.mkv` | `NCED2` · `Clean Ending 2` | **Ending 2** |
| `NCOP.mkv` · `OPED.mkv` | `NCOP` · `OPED` | **Opening** · **Opening & Ending** |
| `NCED1.mkv` next to `ED1.mkv` | `NCED1` | **Ending 1 (creditless)** |

Plex's own titles may show for two minutes after a refresh. Stuck as `OP1`? See
[Episodes and details](#episodes-and-details).

## 🤝 AniDB fair use

> [!WARNING]
> AniDB bans clients that ask too much, and **a ban covers your whole IP**.

Shows still match at once, but their AniDB details come in over time, and no setting speeds that up. Kizuna
never refreshes a show in Plex itself, so run **Refresh Metadata** later to see the details that came in.

| What you see | Why |
|---|---|
| A large library fills in over **several days** | AniDB gives details of at most 200 anime a day |
| A change on AniDB shows up late | Within 6 days, later for a show that ended: see [Cache cleanup](SETTINGS.md#-cache-cleanup) |
| Nothing new from AniDB for a day | Kizuna waits up to 24 hours after a failure: see [Sources and keys](#sources-and-keys) |

Restarts don't reset the limits, as long as Kizuna can write to its data folder. While Kizuna waits for AniDB, the
other sources fill in.

## 📜 Logs

Logs go to `docker logs kizuna` and `logs/kizuna.log` in the data folder, kept per day as
`kizuna-YYYY-MM-DD.log` for [`LOG_RETENTION_DAYS`](SETTINGS.md#-logging) days. Keys and tokens are
[never in them](SECURITY.md#%EF%B8%8F-how-kizuna-is-protected).

| [`LOG_LEVEL`](SETTINGS.md#-logging) | Logs |
|---|---|
| `info` (default) | The `ready` line with the settings, each `match` and how it was decided, each `show built`, and failures such as rejected keys and AniDB pauses and bans |
| `debug` | Also every request, the title-search scores, and each field's source |

- **A warning in place of `ready`:** AniDB's title list didn't download. Shows match only by id until it does.
- **`show built … complete=false`:** AniDB details, part of an episode list, or a source was missing. Refresh the
  show a few minutes later.

## 📊 Match reports

1. Set [**`MATCH_REPORTS=true`**](SETTINGS.md#-logging).
2. Open **`reports/index.html`** in the data folder in a browser. No server is needed.

The index lists every show and unmatched title, newest first, and filters by title, id, mode, or status. A show's
page covers its last 5 builds, one per refresh:

| Part | Shows |
|---|---|
| **What to check** | what looks wrong: untitled episodes, a failed source, an inexact title match |
| **Match** | what Plex sent, and what decided the match |
| **Sources** | the AniDB entries, and each source's offer per field |
| **Episodes** | each episode on each source, and the IMDb episode behind its score |
| **Art** | every image, with its source |
| **Sent to Plex** | the whole answer, each value with its source |
| **Timeline** | how long each source took |
| **Plex requests** | the last 50 requests about the show |

- **An unmatched title** gets `unmatched-<title>-<hash>.html`, with the closest candidates and a fix. The page is
  deleted once the title matches, or after 30 days without a request. **Fix Match** doesn't delete it.
- **A show's page** is deleted after 90 days without a request, and comes back at its next refresh.
- **To start over**, delete the `reports/` folder. Turning reports off keeps it.

> [!TIP]
> **Reporting a bug?** **Copy for a bug report** gives the selected build as Markdown, without folders, request
> URLs, summaries, cast, or image addresses.

## 🧰 Metadata problems

Kizuna won't start, or Plex can't reach it? Read [Troubleshooting](SETUP.md#-troubleshooting). Quoted messages are
from Kizuna's [log](#-logs), except those marked *Plex*.

### Matching

| Symptom | Fix |
|---|---|
| A show doesn't match | `match: nothing found` says why in `how=`. Its [unmatched report](#-match-reports) lists the closest titles. Add an id tag: `Show [anidb-1234]` |
| Wrong show, such as a remake, a sequel, or a movie's whole series | Add an id tag, `[anidb-…]` for a [movie](#-movies-and-specials), or use **Fix Match** |
| An id tag seems ignored | Kizuna doesn't know that id, such as after a typo or when the [id mapping](README.md#-id-mapping) lacks it. It skips the tag without a warning and [matches by GUID or title](#-matching-in-detail) |
| A new anime isn't found by its AniDB id | AniDB's daily title list doesn't have it yet. Refresh the show a day later |
| `match: more than one id tag; only one is allowed` | Keep one tag in the folder and file names |
| `/auto`: `match: id tag needs /tvdb, which is off`, or the same for `/anidb` | Set [that mode's key](SETUP.md#-1-get-your-keys) to turn it on, or change the tag |
| `a request for a mode that is off` | The library's provider URL is for a mode that is off. Set its key, or change the URL |

### Episodes and details

| Symptom | Fix |
|---|---|
| No summaries, only *Episode N* titles | `ANIDB_CLIENT not set` at startup: set `ANIDB_CLIENT`. Otherwise `AniDB details not available` says why. A later **Refresh Metadata** fills them in |
| A `/tvdb` show has no episodes | `show build failed` with `TheTVDB has no episodes for this show`: use `/anidb` for it |
| Episodes in the wrong season | Plex sets seasons from file names and `.plexmatch` hints. Use [MIGRATION.md](MIGRATION.md)'s script |
| Episodes paired with the wrong TVDB episode | [Fix the mapping](MAPPING.md) |
| An episode's IMDb score is wrong or missing | [Correct it in `imdb-custom.conf`](MAPPING.md#-imdb-episode-scores) |
| Openings and endings keep Plex's titles, such as `OP1` | Look for a startup warning about `PLEX_URL`, `PLEX_TOKEN`, or `PLEX_TLS_NAME`, or for `can't set the opening and ending titles in Plex` or `Plex doesn't answer`. Fix it, then run **Refresh Metadata** |
| `Plex's certificate isn't valid for …` | Set [`PLEX_TLS_NAME`](SETTINGS.md#-opening-and-ending-titles) to the certificate's name, then run **Refresh Metadata** |

### Sources and keys

| Symptom | Fix |
|---|---|
| *Plex*: `503` `the show wasn't ready in time` or `the show's sources didn't answer in time` | A source was slow, often AniDB. Plex keeps what it has, and the next refresh gets the show |
| *Plex*: `503` `the show can't be built now` | A source is down with nothing saved, or a needed key isn't set: `show build failed` says which. Plex asks again later |
| `TVDB rejected the API key`, `TMDB rejected the request`, `MyAnimeList rejected the request`, `Plex rejected the request` | That key or `PLEX_TOKEN` is wrong or expired. A user-supported TheTVDB key also needs [`TVDB_PIN`](SETTINGS.md#-accounts--keys). Kizuna retries after 10 minutes |
| `TVDB rejected TVDB_API_KEY: falling back to TVDB_LEGACY_API_KEY` | Fix `TVDB_API_KEY` or `TVDB_PIN`, and restart. Until then, shows get [less from TheTVDB](SETTINGS.md#which-source-answers) |
| `TVDB login failed` | TheTVDB didn't answer, not a key problem. Kizuna retries after 30 seconds |
| `source rejected the request: check its API key / client id` | Check that source's key or client id |
| `AniDB rejected the client` | Use the name and version of an HTTP client registered at anidb.net, then restart |
| `AniDB call failed; backing off` or `AniDB banned this IP` | Kizuna waits longer after each failure, and 24 hours after a ban. Saved details and the other sources fill in |

**Still stuck?** [Open an issue](CONTRIBUTING.md#-reporting-a-problem).
