<div align="center">

<a href="README.md"><img src="assets/logo.png" alt="Kizuna logo" width="72"></a>

# Kizuna · Fixing a wrong mapping

**Correct which AniDB entry is which TVDB series, season, and episode, for your own library.**

[Home](README.md) &nbsp;·&nbsp; [Setup](SETUP.md) &nbsp;·&nbsp; [Guide](GUIDE.md) &nbsp;·&nbsp; [Settings](SETTINGS.md) &nbsp;·&nbsp; **Mapping** &nbsp;·&nbsp; [Migration](MIGRATION.md)

<sub>On this page: [The file](#-the-file) · [Exceptions](#-reading-mapping-list) · [Use cases](#-use-cases) · [Checking it](#-checking-a-correction) · [Pairing](#-how-episodes-are-paired) · [IMDb scores](#-imdb-episode-scores)</sub>

</div>

---

When the [Anime-Lists](https://github.com/Anime-Lists/anime-lists) or [Fribb](https://github.com/Fribb/anime-lists)
list is wrong, write your own correction in **`anime-list-custom.xml`** in the data folder. Your entries win over
[both lists](README.md#-id-mapping).

| A correction changes | How |
|---|---|
| 🎯 Matching | which AniDB entry a folder tag such as `[tvdb-…]` or `[mal-…]` points to |
| 📺 `/tvdb` shows | which AniDB entries make up a TVDB series, and which one supplies the show details |
| 🖼️ `/anidb` episodes | which TVDB episode gives each AniDB episode its thumbnail, summary, and date |
| 🏷️ Episode titles | which episodes are [paired](#-how-episodes-are-paired) across AniDB, TheTVDB, and TheMovieDb |

## 📄 The file

```xml
<anime-list>
  <anime anidbid="1234" tvdbid="56789" defaulttvdbseason="2" episodeoffset="0">
    <name>My Show Season 2</name>   <!-- optional, just a note for you -->
    <mapping-list>                  <!-- optional: per-episode exceptions -->
      <mapping anidbseason="1" tvdbseason="0">;9-1;</mapping>
    </mapping-list>
  </anime>
</anime-list>
```

| Attribute | Meaning |
|---|---|
| `anidbid` | the AniDB entry, from its page: `anidb.net/anime/1234` |
| `tvdbid` | the TVDB series id. Anything else, such as `movie`, `OVA`, or `unknown`, or left out: no TVDB series |
| `defaulttvdbseason` | the entry's TVDB season: `a` is absolute order, `0` specials. **Always set it when `tvdbid` is a number.** Left out, it counts as `0`: the entry becomes specials only, [its own show](GUIDE.md#-movies-and-specials) |
| `episodeoffset` | AniDB episode *N* is TVDB episode *N* + offset in that season. Default `0`. Episodes landing at 0 or below get no pair |
| `tmdbtv` · `tmdbid` · `imdbid` | TheMovieDb TV show (one number) · TheMovieDb movie · IMDb id, `tt…` |
| `malid` · `annid` · `anilistid` · `kitsuid` | MyAnimeList · Anime News Network · AniList · Kitsu id. Left out, `0`, or not a number: the Fribb list's |
| `tmdbseason` · `tmdboffset` | the same as `defaulttvdbseason` · `episodeoffset`, for the `tmdbtv` show. Without `tmdbseason`, `tmdboffset` is ignored. TheMovieDb then pairs at TheTVDB's season and number in `/anidb`, and by absolute number in `/tvdb`. The entry also never [starts](#-how-episodes-are-paired) the TheMovieDb show |

To turn your corrections off, delete the file or leave only `<anime-list/>` in it.

> [!WARNING]
> **An entry replaces that AniDB id's whole entry from both lists**, except the `malid`, `annid`, `anilistid`, and
> `kitsuid` ids. One you leave out keeps the Fribb list's value, so a `[mal-…]` style folder tag still matches. With
> the same `anidbid` twice in the file, the later entry wins.

## 📖 Reading `<mapping-list>`

A `<mapping>` pairs specific episodes differently from `episodeoffset`:

```xml
<mapping anidbseason="1" tvdbseason="0">;9-1;18-2;</mapping>
<!--     AniDB side      TVDB side      pairs: "AniDB episode - TVDB episode" -->
```

| Attribute | Values |
|---|---|
| `anidbseason` | `1`: regular episodes. `0` or left out: specials, numbered `S1` 1, openings and endings `C1` 101, trailers `T1` 201, parodies `P1` 301, other `O1` 401. Endings keep their C number here, though Plex shows them from 151 |
| `tvdbseason` | the TVDB season the episodes land in: `0` specials, `a` absolute order |
| `tmdbseason` | the same for the `tmdbtv` show. A `<mapping>` moves only the episodes of the sites it names. A `<mapping>` with neither `tvdbseason` nor `tmdbseason` is ignored |

| Written | Means |
|---|---|
| `;9-1;` | AniDB episode **9** is TVDB episode **1** |
| `;9-1;18-2;` | AniDB 9 → TVDB 1, and AniDB 18 → TVDB 2 |
| `;5-5+6;` | AniDB 5 is TVDB 5 *and* 6, a double episode. Kizuna uses the first, TVDB 5 |
| `;2-0;` | AniDB 2 has **no** TVDB episode |
| `start="10" end="17" offset="-1"` | AniDB 10 … 17 are TVDB 9 … 16, shifted by `offset` |
| `start="1156" offset="-1155"` | no `end`: AniDB 1156 onward are TVDB 1, 2, 3… A range of specials stays inside its block of 100: `start="101"` covers `C1` … `C99` |
| `offset="7"`, no `start` or `end` | every episode of the `anidbseason` is shifted. For specials, `S1` … `S99` only |

When rules overlap, the most specific wins:

```mermaid
flowchart TD
    A["AniDB episode"] --> P{"listed in a<br/>;a-t; pair?"}
    P -- yes --> R1["✅ that pair"]
    P -- no --> G{"inside a<br/>start…end range?"}
    G -- yes --> R2["✅ episode + offset"]
    G -- no --> O{"inside an<br/>open range?"}
    O -- yes --> R2
    O -- no --> D["✅ defaulttvdbseason<br/>+ episodeoffset<br/><i>regular episodes.<br/>Specials: see pairing rule 3</i>"]
```

**One episode in two `<mapping>`s of an entry:** a real episode beats "none", so `;1-0;` under `tvdbseason="0"`
plus `;1-26;` under `tvdbseason="1"` makes special 1 S01E26. Two different episodes: the first wins, and the log
says `an AniDB episode is paired with two different episodes`.

> [!WARNING]
> **Ignored without a message:** a pair with AniDB episode 0, and a range with `start` below 1, `end` but no `start`,
> `end` before `start`, or more than 5000 episodes. [Check the result in the log](#-checking-a-correction).

## 🧩 Use cases

| # | Problem | Fix |
|---|---|---|
| [1](#uc1) | no TVDB series, or the wrong one | `tvdbid` + `defaulttvdbseason` |
| [2](#uc2) | a sequel is a later TVDB season | `defaulttvdbseason="3"` |
| [3](#uc3) | a second cour continues the same TVDB season | `episodeoffset="12"` |
| [4](#uc4) | a long series in TheTVDB's absolute order | `defaulttvdbseason="a"` |
| [5](#uc5) | recaps that TheTVDB files as specials | pairs + ranges |
| [6](#uc6) | AniDB specials that are TVDB specials | `anidbseason="0"` pairs |
| [7](#uc7) | an OVA among TheTVDB's specials | `defaulttvdbseason="0"` |
| [8](#uc8) | a season TheTVDB splits in two | a range into season 2 |
| [9](#uc9) | a movie, kept out of the TV series | `tvdbid="movie"` |

<details open>
<summary><b><a id="uc1"></a>1 · The show has no TVDB series, or the wrong one</b></summary>

AniDB 1234 is TVDB series 56789, from season 1:

```xml
<anime anidbid="1234" tvdbid="56789" defaulttvdbseason="1" episodeoffset="0" />
```

</details>

<details>
<summary><b><a id="uc2"></a>2 · A sequel is a later TVDB season</b></summary>

AniDB's entry for season 3 is TVDB season 3:

```xml
<anime anidbid="1236" tvdbid="56789" defaulttvdbseason="3" episodeoffset="0" />
```

| AniDB 1236 | TheTVDB |
|---|---|
| episode 1 | S03E01 |
| episode 12 | S03E12 |

</details>

<details>
<summary><b><a id="uc3"></a>3 · A second cour continues the same TVDB season</b></summary>

AniDB gives episodes 13–24 their own entry. TheTVDB keeps them in season 1:

```xml
<anime anidbid="1235" tvdbid="56789" defaulttvdbseason="1" episodeoffset="12" />
```

| AniDB 1235 | TheTVDB |
|---|---|
| episode 1 | S01E13 |
| episode 12 | S01E24 |

</details>

<details>
<summary><b><a id="uc4"></a>4 · A long series in TheTVDB's absolute order</b></summary>

Use `a` and the number of episodes before this entry, here 61:

```xml
<anime anidbid="1240" tvdbid="56789" defaulttvdbseason="a" episodeoffset="61" />
```

| AniDB 1240 | TheTVDB |
|---|---|
| episode 1 | absolute 62, in whichever season TheTVDB has it |

</details>

<details>
<summary><b><a id="uc5"></a>5 · Recaps that TheTVDB files as specials</b></summary>

AniDB's episodes 9 and 18 are recaps that TheTVDB has as specials S00E01 and S00E02, so later episodes fall one,
then two, behind:

```xml
<anime anidbid="1234" tvdbid="56789" defaulttvdbseason="1" episodeoffset="0">
  <mapping-list>
    <mapping anidbseason="1" tvdbseason="0">;9-1;18-2;</mapping>
    <mapping anidbseason="1" tvdbseason="1" start="10" end="17" offset="-1"/>
    <mapping anidbseason="1" tvdbseason="1" start="19" end="26" offset="-2"/>
  </mapping-list>
</anime>
```

| AniDB | TheTVDB | Rule |
|---|---|---|
| 1 … 8 | S01E01 … S01E08 | default |
| **9** | **S00E01** | `;9-1;` |
| 10 … 17 | S01E09 … S01E16 | range, `offset="-1"` |
| **18** | **S00E02** | `;18-2;` |
| 19 … 26 | S01E17 … S01E24 | range, `offset="-2"` |

</details>

<details>
<summary><b><a id="uc6"></a>6 · AniDB specials that are TVDB specials</b></summary>

Specials pair by number only on the series' first entry, by [pairing rule 3](#-how-episodes-are-paired). Here
AniDB's `S1` and `S3` are TheTVDB's S00E04 and S00E05, and `S2` has none:

```xml
<anime anidbid="1234" tvdbid="56789" defaulttvdbseason="1" episodeoffset="0">
  <mapping-list>
    <mapping anidbseason="0" tvdbseason="0">;1-4;2-0;3-5;</mapping>
  </mapping-list>
</anime>
```

</details>

<details>
<summary><b><a id="uc7"></a>7 · An OVA that TheTVDB lists among the specials</b></summary>

A two-episode OVA is TheTVDB's S00E07 and S00E08:

```xml
<anime anidbid="1250" tvdbid="56789" defaulttvdbseason="0" episodeoffset="6" />
```

In `/tvdb` its titles land there. Its own folder stays [its own show](GUIDE.md#-movies-and-specials).

</details>

<details>
<summary><b><a id="uc8"></a>8 · A season that TheTVDB splits in two</b></summary>

TheTVDB splits AniDB's 24 episodes into S01E01–12 and S02E01–12:

```xml
<anime anidbid="1234" tvdbid="56789" defaulttvdbseason="1" episodeoffset="0">
  <mapping-list>
    <mapping anidbseason="1" tvdbseason="2" start="13" end="24" offset="-12"/>
  </mapping-list>
</anime>
```

| AniDB | TheTVDB |
|---|---|
| 1 … 12 | S01E01 … S01E12 (default) |
| 13 … 24 | S02E01 … S02E12 (range) |

</details>

<details>
<summary><b><a id="uc9"></a>9 · A movie, kept out of the TV series</b></summary>

`tvdbid="movie"`: no TVDB series. The `tmdbid` movie gives the artwork and details:

```xml
<anime anidbid="1260" tvdbid="movie" tmdbid="98765" imdbid="tt1234567" malid="4321" />
```

</details>

## ✅ Checking a correction

1. **Restart Kizuna**, such as with `docker restart kizuna`, or wait up to a day for Kizuna to read the file again.
2. In Plex, run **Refresh Metadata** on the show.
3. With [`LOG_LEVEL=debug`](SETTINGS.md#-logging), find the show's lines:

| Log line | Tells you |
|---|---|
| `anime-list-custom.xml ignored` | the file has an XML error. Kizuna keeps the entries of the last version it could read until it restarts, then uses none until you fix the file |
| `anime-list-custom.xml unreadable` | Kizuna can't open the file, such as for its permissions. As above |
| `anime-list-custom.xml is empty` | the file was empty when Kizuna read it. Kizuna keeps the entries of the last version it could read until it restarts. Save the file again, or [turn your corrections off](#-the-file) |
| `skipped entries without a usable anidbid … first="anime 3: anidbid=12a"` | those entries are skipped. `anime 3` is the third `<anime>`: give it an AniDB number |
| `episode pairing … exceptions=18 … paired_tvdb=26` | `/anidb` only: AniDB episodes the entry's exceptions cover, and episodes paired with TheTVDB |
| `episode titles: source used … anidb=24 tvdb=0` | both modes: where each episode title came from |

> [!TIP]
> Send a fix that helps everyone upstream to [Anime-Lists](https://github.com/Anime-Lists/anime-lists), and delete
> it from yours once it's in their list.

## 🔗 How episodes are paired

**The entry that starts the series** is the lowest AniDB id in TVDB season 1 or `a` with offset 0. Without one, it is
the lowest AniDB id that isn't specials only. For TheMovieDb, `tmdbseason` and `tmdboffset` decide it the same way.

**AniDB and TheTVDB** pair by the first rule that applies:

1. The per-episode exceptions, as [above](#-reading-mapping-list).
2. The entry's TVDB season and episode offset. A later entry in `a` with offset 0 pairs nothing this way: give it
   its real offset.
3. An AniDB special the mapping doesn't list pairs with TheTVDB's special of the same number, `S1` with `S00E01`.
   This holds only on the entry that starts the series, when it isn't in TVDB season 0. Specials numbered 101
   and up pair only through an exception.

**The other sites**, per mode:

- **`/anidb`**: TheMovieDb pairs the same way by its own season, offset, and exceptions, else at TheTVDB's season
  and number.
- **`/tvdb`**: through AniDB. When two entries land on the same TVDB episode, the lower AniDB id wins. An episode
  without an AniDB counterpart pairs by absolute number, and a special by its number in season 0. An episode whose
  AniDB entry is on another TheMovieDb show gets no TheMovieDb title or crew.

> [!TIP]
> In `/tvdb` a show spans several AniDB entries, and AniDB's details
> [come in over time](GUIDE.md#-anidb-fair-use). If episode titles are missing after the first scan, refresh the show
> later.

## 🎯 IMDb episode scores

An episode's [IMDb score](SETTINGS.md#imdb-scores) comes from the IMDb episode with the id TheTVDB or Plex has for
it, else the one at its place in the series. Where IMDb and TheTVDB number a series differently, some episodes get
no score or their neighbour's. Correct that in **`imdb-custom.conf`** in the data folder, which Kizuna creates with
commented-out examples.

```text
[tt0953916]              # the IMDb series: the tt… in the address of its imdb.com page
imdb S1E6 = extra        # a recap only IMDb has
tvdb S2E5 = none         # an episode IMDb doesn't have
tvdb S2E8 = imdb S2E7    # the same episode, numbered differently
tvdb S0E1 = tt1234567    # a special, by its IMDb episode id
```

| Line | Use it when |
|---|---|
| `imdb S1E6 = extra`, `imdb S1E6-8 = extra` | IMDb lists an episode TheTVDB doesn't. The episodes around it get their scores back |
| `tvdb S2E5 = none`, `tvdb S2E5-6 = none` | TheTVDB lists an episode IMDb doesn't. It gets no IMDb score |
| `tvdb S2E8 = imdb S2E7`, `tvdb S0E1 = tt1234567` | an episode has the wrong IMDb score, or a special has none |

Numbers after `tvdb` are TheTVDB's, in `/anidb` too. Numbers after `imdb` are IMDb's. The
[match report](GUIDE.md#-match-reports) shows both, as in `7.5: in order (IMDb S1E7)`.

> [!IMPORTANT]
> After an edit, restart Kizuna or wait up to a day, then run **Refresh Metadata** on the show in Plex. Kizuna skips a line
> it can't read and logs `IMDb corrections: line skipped` with the reason.
