<div align="center">

<img src="assets/logo.png" alt="Kizuna logo: the kanji 絆" width="160">

# Kizuna

**An anime metadata provider for Plex that keeps your absolute episode numbers.**

*Kizuna* means "bond". It ties AniDB, TheTVDB, TheMovieDb, MyAnimeList, Anime News Network, IMDb, and Plex's
own metadata service into one Plex provider.

![Plex Media Server 1.43+](https://img.shields.io/badge/Plex_Media_Server-1.43%2B-e5a00d?style=flat-square&logo=plex&logoColor=white)
![Docker image](https://img.shields.io/badge/Docker-~10_MB-2496ed?style=flat-square&logo=docker&logoColor=white)
![amd64 · arm64](https://img.shields.io/badge/arch-amd64_·_arm64-555?style=flat-square)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue?style=flat-square)](LICENSE)
<br>
[![ci](https://github.com/KurtzPT/kizuna/actions/workflows/ci.yml/badge.svg)](https://github.com/KurtzPT/kizuna/actions/workflows/ci.yml)
[![docker](https://github.com/KurtzPT/kizuna/actions/workflows/docker.yml/badge.svg)](https://github.com/KurtzPT/kizuna/actions/workflows/docker.yml)
[![Latest release](https://img.shields.io/github/v/release/KurtzPT/kizuna?style=flat-square&label=release&sort=semver)](https://github.com/KurtzPT/kizuna/releases/latest)

**Home** &nbsp;·&nbsp; [Setup](SETUP.md) &nbsp;·&nbsp; [Guide](GUIDE.md) &nbsp;·&nbsp; [Settings](SETTINGS.md) &nbsp;·&nbsp; [Mapping](MAPPING.md) &nbsp;·&nbsp; [Migration](MIGRATION.md)

<sub>On this page: [Quick start](#-quick-start) · [How it works](#-how-it-works) · [Modes](#%EF%B8%8F-modes) · [Matching](#-how-a-show-is-found) · [Sources](#-sources) · [Reports](#-match-reports)</sub>

</div>

---

## ✨ What it is

Kizuna is a **custom metadata provider**, the new kind of Plex agent, running next to Plex as a small web service.

| Feature | What you get |
|---|---|
| 🔢 **Absolute numbering** | Episode 148 stays episode 148, in every mode |
| 🗂️ **Three modes** | One AniDB entry per show, one TVDB series per show, or [both in one library](#auto-both-in-one-library) |
| 🏷️ **Matches by id** | An id tag such as `[anidb-8550]` or `[mal-21]` in the folder name picks the show |
| 🔀 **Per-field sources** | Set the source order for each field: titles, summaries, posters, cast… |
| ⭐ **Audience scores** | TheMovieDb's and IMDb's scores on shows and episodes |
| 🖼️ **Your files win** | `poster.jpg`, `fanart.jpg`, and `theme.mp3` beat every online source, with [Plex Local Media](SETUP.md#-3-register-kizuna-in-plex) added |
| 📊 **Match reports** | An optional [page per show](#-match-reports): how it matched, where each value came from |
| 🤝 **Plays fair** | Keeps to every source's [usage rules](#-fair-use), so none blocks your IP |
| 🪶 **Small** | A ~10 MB Docker image, for amd64 and arm64 |

## 🚀 Quick start

1. [Get an AniDB client name and the API keys](SETUP.md#-1-get-your-keys) for the sources you want.
2. [Run Kizuna](SETUP.md#-2-run-kizuna) with Docker Compose, plain Docker, or Unraid.
3. [Add it to Plex](SETUP.md#-3-register-kizuna-in-plex) as a metadata provider, with the URL of your [mode](#%EF%B8%8F-modes).
4. [Point a library at it](SETUP.md#-4-point-a-library-at-it), then scan and refresh.

> [!TIP]
> **Coming from HAMA + Absolute Series Scanner?** [MIGRATION.md](MIGRATION.md) moves a library over without renaming
> files.

## 🧭 How it works

```mermaid
flowchart LR
    F["📁 Your files<br/>Show [anidb-23]/Show - 05.mkv"] --> S["Plex TV Series<br/>scanner"]
    S -- "show · S01E05" --> K(["絆 Kizuna"])
    K -- "titles, summaries,<br/>artwork, cast…" --> P["📺 Plex library"]
    K <--> A[("AniDB · TheTVDB · TheMovieDb<br/>MyAnimeList · Anime News Network<br/>IMDb · Plex")]
    L["🖼️ Plex Local Media <i>(optional)</i><br/>poster.jpg, theme.mp3"] -.-> P
```

Kizuna [finds the show](#-how-a-show-is-found) and describes it.

> [!IMPORTANT]
> Plex's scanner sets each file's season and episode from its name and `.plexmatch` hints, and Kizuna can't change
> them. **Name your files and folders the way your [mode](#%EF%B8%8F-modes) expects.**

---

## 🗂️ Modes

Each mode has its own provider URL. A library uses one.

| Mode | A show in Plex is… | Files look like | Pick it when | Needs |
|---|---|---|---|---|
| **`/anidb`** | one **AniDB entry** | `Show - 01.mkv` … `Show - 148.mkv` | every season or sequel is its own folder | `ANIDB_CLIENT` |
| **`/tvdb`** | one **TVDB series** | `Show - S02E26.mkv` | one folder per series, with seasons | a TheTVDB key |
| **`/auto`** | either, **per folder** | both, side by side | your library mixes the two | either |

A mode is **on** when the [key](SETUP.md#-1-get-your-keys) in its **Needs** column is set, and **off** without it.

*Attack on Titan* in `/anidb` and `/tvdb`:

```mermaid
flowchart LR
    subgraph src[" "]
        direction TB
        A1["AniDB<br/><b>Shingeki no Kyojin</b><br/>25 episodes"]
        A2["AniDB<br/><b>Shingeki no Kyojin Season 2</b><br/>12 episodes"]
    end
    subgraph anidb["/anidb → two shows"]
        direction TB
        P1["📺 Shingeki no Kyojin<br/>S01E01 … S01E25"]
        P2["📺 Shingeki no Kyojin Season 2<br/>S01E01 … S01E12"]
    end
    subgraph tvdb["/tvdb → one show"]
        direction TB
        T1["📺 Attack on Titan<br/>Season 1: E01 … E25<br/>Season 2: E26 … E37"]
    end
    A1 --> P1
    A2 --> P2
    A1 --> T1
    A2 --> T1
```

### `/anidb`: one AniDB entry per show

```text
📁 Hunter x Hunter (2011) [anidb-8550]
 ├─ Hunter x Hunter - 001.mkv        →  S01E01
 ├─ Hunter x Hunter - 148.mkv        →  S01E148
 ├─ Hunter x Hunter - S00E01.mkv     →  Specials · special 1
 └─ Hunter x Hunter - S00E101.mkv    →  Specials · opening 1
```

**Season 1** holds every regular episode. **Season 0** holds the rest, in number blocks:

| AniDB type | Plex episodes |
|---|---|
| `S` specials | `S00E01` … |
| `C` openings | `S00E101` … |
| `C` endings | `S00E151` … |
| `T` trailers | `S00E201` … |
| `P` parodies | `S00E301` … |
| `O` other | `S00E401` … |

> [!TIP]
> Name openings and endings `OP1`, `NCED2`…, and Plex makes them **extras** instead of specials.
> Kizuna can title them *Opening 1*. See [openings and endings](GUIDE.md#-openings-and-endings).

- **Movies** are one episode, `S01E01`, with the movie's title and summary.
- **Episode thumbnails**, and the summaries, dates, and runtimes AniDB lacks, come from TheTVDB, then Plex.
  [`EPISODE_FILL_SOURCES`](SETTINGS.md#-sources-per-field) changes that order.
- **While [AniDB is paused](GUIDE.md#-anidb-fair-use)** or at its daily limit, episodes show as *Episode N* until a later refresh.

### `/tvdb`: one TVDB series per show

```text
📁 Attack on Titan [tvdb-267440]
 ├─ Attack on Titan - S01E01.mkv     →  Season 1 · episode 1
 ├─ Attack on Titan - S01E25.mkv     →  Season 1 · episode 25
 ├─ Attack on Titan - S02E26.mkv     →  Season 2 · episode 26   ← keeps counting
 └─ Attack on Titan - S02E37.mkv     →  Season 2 · episode 37
```

- **Seasons and episodes** are TheTVDB's, and numbers keep counting: season 2 starts at **26**. A `Season 02/`
  folder works, but `S02` in the name is enough.
- **Specials** are season 0, with TheTVDB's numbers.
- **Show details** come from the series' first AniDB entry, and **episode titles** come from each season's entry.
- **Movies and OVAs** without a TVDB series, or among the series' specials, are their own `/anidb`
  shows. See [movies and specials](GUIDE.md#-movies-and-specials).
- A series with no episodes on TheTVDB needs `/anidb`.

### `/auto`: both in one library

`/auto` picks the mode for each show folder:

```mermaid
flowchart TD
    D["📁 show folder"] --> Q{"id tag, or<br/>existing GUID?"}
    Q -- "[anidb-8550]<br/>[anidb2-…]" --> AN["/anidb rules"]
    Q -- "[tvdb-267440]<br/>[tvdb3-…]" --> TV["/tvdb rules"]
    Q -- "other id,<br/>or none" --> DEF["the default mode"]
```

```text
📁 Anime
 ├─ 📁 Hunter x Hunter (2011) [anidb-8550]     ← /anidb: Hunter x Hunter - 148.mkv
 ├─ 📁 Attack on Titan [tvdb-267440]           ← /tvdb:  Attack on Titan - S02E26.mkv
 └─ 📁 Cowboy Bebop                            ← the default mode
```

A folder with no AniDB or TVDB tag or GUID gets the default mode, `/anidb` unless you set
[`AUTO_DEFAULT`](SETTINGS.md#-matching--titles).

> [!NOTE]
> With only one of `/anidb` and `/tvdb` on, `/auto` uses that mode for every show, except a show tagged for the
> other mode, which gets no match.

## 🔍 How a show is found

The first piece of evidence that names a show wins:

| | Evidence | Example |
|---|---|---|
| 1 | **An id tag** in the folder or file name | `[anidb-69]` `[tvdb-81797]` `[tmdb-37854]` `[imdb-tt0388629]` `[mal-21]` `[anilist-21]` `[kitsu-12]` `[ann-13]`, or the same in `{…}` |
| 2 | **The GUID Plex already has** from another agent | `com.plexapp.agents.thetvdb://81797`, a HAMA `anidb-69` GUID, `imdb://tt0388629` |
| 3 | **AniDB title search** | `Hunter x Hunter` + year 2011 → *Hunter x Hunter (2011)*, not the 1999 series |

- **Fix Match** lists the show the tag or GUID names first, then results for the title you type. You don't need to
  unmatch the show first.
- **Ids from other sites** lead to an AniDB entry through the [id mapping](#-id-mapping).

> [!TIP]
> **Tag your show folders**, one id tag per show. A tag picks the show before the GUID or a title search.

More in [matching in detail](GUIDE.md#-matching-in-detail).

---

## 📚 Sources

- [**AniDB**](https://anidb.net)
- [**TheTVDB**](https://thetvdb.com)
- [**TheMovieDb**](https://www.themoviedb.org)
- [**MyAnimeList**](https://myanimelist.net)
- [**Anime News Network**](https://www.animenewsnetwork.com/encyclopedia/)
- [**IMDb**](https://www.imdb.com), for [audience scores](SETTINGS.md#imdb-scores).
- **Plex**, through [its own metadata service](GUIDE.md#-plex-as-a-source).

See [which keys each mode needs](SETUP.md#-1-get-your-keys), [what each source supplies](SETTINGS.md#which-source-answers),
and [how to set each field's source order](SETTINGS.md#-sources-per-field).

### 🔗 Id mapping

Two community lists connect AniDB to every other site:

| List | Adds |
|---|---|
| [Anime-Lists](https://github.com/Anime-Lists/anime-lists) | TheTVDB, TheMovieDb, and IMDb ids, and how episodes line up with TheTVDB's seasons |
| [Fribb/anime-lists](https://github.com/Fribb/anime-lists) | MyAnimeList, AniList, Kitsu, and ANN ids, and the TheTVDB, TheMovieDb, and IMDb ids Anime-Lists lacks |

To fix a wrong mapping or IMDb episode score, see [MAPPING.md](MAPPING.md).

### 🏷️ Episode titles and pairing

Episode titles come from AniDB, TheTVDB, TheMovieDb, or Plex, in the [order](SETTINGS.md#-sources-per-field) and
[language](SETTINGS.md#-matching--titles) you set. Kizuna [**pairs**](MAPPING.md#-how-episodes-are-paired) each episode with the same one
on the other site through the [id mapping](#-id-mapping). Wrong title or thumbnail? [Fix the mapping](MAPPING.md).

<a name="-anidb-fair-use"></a>

### 🤝 Fair use

Kizuna always keeps to each source's usage rules. AniDB's are the strictest, so a large library
[fills in slowly](GUIDE.md#-anidb-fair-use).

---

## 📊 Match reports

Set [`MATCH_REPORTS=true`](SETTINGS.md#-logging) for a page per show, matched or not: how it matched, which
source gave each value, and what looks wrong. See [match reports](GUIDE.md#-match-reports).

---

<div align="center">

**[Set it up →](SETUP.md)**

<sub>Metadata from <a href="https://anidb.net">AniDB</a>, <a href="https://thetvdb.com">TheTVDB</a>,
<a href="https://www.themoviedb.org">TheMovieDb</a>, <a href="https://myanimelist.net">MyAnimeList</a>, the
<a href="https://www.animenewsnetwork.com/encyclopedia/">Anime News Network encyclopedia</a>, and
<a href="https://www.imdb.com">IMDb</a>. Id mappings from
<a href="https://github.com/Anime-Lists/anime-lists">Anime-Lists</a> and
<a href="https://github.com/Fribb/anime-lists">Fribb/anime-lists</a>.</sub>

<sub>Information courtesy of IMDb (https://www.imdb.com). Used with permission.</sub>

<sub>Copyright © 2026 KurtzPT · Kizuna is free software under the <a href="LICENSE">GNU General Public License v3.0</a>,
with no warranty.</sub>

</div>
