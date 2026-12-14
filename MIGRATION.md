<div align="center">

<a href="README.md"><img src="assets/logo.png" alt="Kizuna logo" width="72"></a>

# Kizuna · Migrating from HAMA

**Move a HAMA + Absolute Series Scanner library to Kizuna without renaming a single file.**

[Home](README.md) &nbsp;·&nbsp; [Setup](SETUP.md) &nbsp;·&nbsp; [Guide](GUIDE.md) &nbsp;·&nbsp; [Settings](SETTINGS.md) &nbsp;·&nbsp; [Mapping](MAPPING.md) &nbsp;·&nbsp; **Migration**

<sub>On this page: [How it works](#-how-it-works) · [What migrates](#-what-can-be-migrated) · [Before you start](#-before-you-start) · [Steps](#-1-install-the-script) · [Adding episodes later](#-adding-episodes-later) · [Reference](#-what-the-script-writes)</sub>

</div>

---

## 🧭 How it works

A Kizuna library uses Plex's **Plex TV Series** scanner, which numbers each file from its name. Some Absolute Series
Scanner names land on the wrong number. A [`.plexmatch`](https://support.plex.tv/articles/plexmatch/) `ep:` line in
the show folder gives the scanner the right one:

```mermaid
flowchart LR
    F["📁 Show - 033.mkv"] --> S["Plex TV Series scanner"]
    H["📄 .plexmatch<br/>ep: S02E33: Show - 033.mkv"] -.-> S
    S -->|"without the hint: S01E33 ❌<br/>with the hint: S02E33 ✅"| K(["絆 Kizuna<br/>titles, summaries, art"])
```

`scripts/kizuna-migrate.sh` writes those lines, one `.plexmatch` per show. Your files stay untouched.

## ✅ What can be migrated

| HAMA mode | Folder, episode | Script → provider | Hints for |
|---|---|---|---|
| **`anidb`** | `[anidb-23]` or none, absolute `- 033` | `-m anidb` → `/anidb` | specials, trailers, a lone unnumbered movie |
| **`tvdb3`** | `[tvdb3-81797]`, absolute `S02E26` | `-m tvdb` → `/tvdb` | every episode outside season 1 |
| **`tvdb`** | `[tvdb-81797]`, per season `S02E01` | `-m tvdb` → `/tvdb` | every episode outside season 1, [renumbered](#plain-tvdb-folders-per-season-numbers) to absolute |
| a mix | any | `-m auto` → `/auto` | per folder, by its tag ([rules](#auto-rules)) |
| `anidb2`–`anidb4`, `tvdb2`, `tvdb4`–`tvdb6` | `[anidb2-23]`, `[tvdb4-81797]`… | `-m anidb` → `/anidb`, `-m tvdb` → `/tvdb`, with a warning | as for `anidb` or `tvdb3`, in Kizuna's numbering, not HAMA's |

- **`[anidb2-…]`, `[tvdb4-…]`, and the other orders in the last row** still find the right show. Check their hints
  against your files.
- **`[tmdb-…]` and `[imdb-…]` folders** get the rules of the `-m` mode. With `-m auto` they get the default mode's
  rules, as [`auto` rules](#auto-rules) says. The script gives no warning for them.
- **Openings and endings** such as `NCOP1` stay [extras](#openings-and-endings) and get no hints.
- **Left out on purpose:** HAMA's collections, online theme songs, and rating badges. Local `theme.mp3` files still
  work through *Plex Local Media*, which [setup step 3](SETUP.md#-3-register-kizuna-in-plex) adds.

> [!IMPORTANT]
> **Tag plain HAMA `tvdb` shows `[tvdb-…]`**, with no digit after `tvdb`, before the dry run. Without the tag, the
> folder's episodes get no hints and land on the wrong numbers.

## 🧪 Before you start

- [ ] **Set up Kizuna** and add it to Plex with [SETUP.md](SETUP.md), but don't switch a library yet.
- [ ] **Back up the Plex database:** stop Plex and copy its `Plug-in Support/Databases` folder.
- [ ] **Try a test library first** with two or three copied show folders, through step 4.
- [ ] **Save watched states elsewhere**, such as with Trakt: Plex may lose them. Check them in the test library.

> [!WARNING]
> The script handles common layouts, **not every library**. A misread file name puts a wrong title on an episode:
> read the whole dry run before you apply anything.

---

## 📦 1. Install the script

Run it on a machine that **can write to the library folder** and, for `tvdb` and `auto`, **reach Kizuna**, such
as a desktop with the NAS share mounted.

```bash
curl -fsSLO https://raw.githubusercontent.com/KurtzPT/kizuna/main/scripts/kizuna-migrate.sh
chmod +x kizuna-migrate.sh
```

| | Needs | Library path |
|---|---|---|
| **Linux, NAS** | `bash` 4.4+, `curl`, and `jq`. On a NAS such as Unraid, Synology, or TrueNAS, run it on the host, with its path | `/mnt/user/Anime` |
| **macOS** | `brew install bash jq`, then start it as `"$(brew --prefix)/bin/bash" kizuna-migrate.sh …` (macOS ships bash 3.2) | `/Volumes/Anime` |
| **Windows, WSL** (recommended) | `wsl --install`, then `sudo apt install curl jq` in Ubuntu. For a share: `sudo mkdir -p /mnt/anime && sudo mount -t drvfs '\\nas\Anime' /mnt/anime` | `/mnt/d/Anime` |
| **Windows, Git Bash** | [Git for Windows](https://git-scm.com/download/win) and `winget install jqlang.jq` | `/d/Anime`, `//nas/Anime` |

- `anidb` mode needs `curl` and `jq` only for [opening and ending numbers](#openings-and-endings-with-variants).
- Give `-u` Kizuna's **LAN address**, such as `http://192.168.1.10:32600`, not `localhost` inside WSL.
- Run it as the owner of the library files if you can.

**"Kizuna is not ready" or "Kizuna not reachable"?** `/health` must answer `ok`:

| Cause | Fix |
|---|---|
| Kizuna has just started | wait until `/health` answers `ok` |
| [`ALLOW_FROM`](SETTINGS.md#%EF%B8%8F-access) lets in only the Plex server | add the machine that runs the script |
| `-u` has a domain name that isn't [always allowed](SETTINGS.md#%EF%B8%8F-access) | add the name to `ALLOWED_HOSTS` |

## 🔍 2. Dry run

Without `-a`, the script only prints the plan. Save it and read all of it:

```bash
./kizuna-migrate.sh -m auto -u http://192.168.1.10:32600 /mnt/user/Anime > plan.txt 2>&1

grep -c '^  + ' plan.txt         # hints planned
grep '^WARNING' plan.txt         # everything the script left alone
grep 'files to write' plan.txt   # summary
```

If Kizuna, `curl`, or `jq` is missing, `tvdb` mode stops. `anidb` and `auto` carry on, with a `note:` on what they can't
plan.

| Look for | Means | Fix |
|---|---|---|
| an episode number that doesn't match the file | the name was misread | write that hint [by hand](#-your-own-plexmatch-files) |
| a special, opening, or ending on an unexpected `S00E` number | AniDB's own numbering | check the [variants](#openings-and-endings-with-variants) |
| `SP1` and `OVA1` both on `S00E01` | Plex shows them as one episode | rename them, or write their hints [by hand](#-your-own-plexmatch-files) |
| a `tvdb` season that's off, `S03` where you expect `S02` | TheTVDB's seasons differ, or a wrong mapping | [fix the mapping](MAPPING.md) |
| renumbered `[tvdb-…]` files off by one, or one with no hint | see [plain `tvdb` folders](#plain-tvdb-folders-per-season-numbers) | compare with TheTVDB |
| a show with no hints | already fine, an untagged plain `tvdb` folder, or not matched | read its `WARNING` lines |
| any `WARNING` | a file or show the script left alone | fix it by hand, or accept it |

Fix folders and file names, then **run the dry run again** until the plan is right. Stuck?
[Open an issue](https://github.com/KurtzPT/kizuna/issues/new?template=2-migration-script.yml) with a few file names
and their dry-run lines.

## 📝 3. Apply the hints

Run **exactly the same command**, plus `-a`:

```bash
./kizuna-migrate.sh -m auto -u http://192.168.1.10:32600 -a /mnt/user/Anime
```

> [!WARNING]
> **There's no undo:** the script can't tell its `ep:` lines from yours, so you remove them by hand. Back up your
> existing `.plexmatch` files first.

Until step 4, the library works as before.

## 🔁 4. Switch the library

Do [SETUP step 4](SETUP.md#-4-point-a-library-at-it): pick the scanner **Plex TV Series** and your Kizuna agent, then
run **Scan Library Files** and **Refresh All Metadata**.

## 🧹 5. Clean up

Once no library uses them, delete `Plug-ins/Hama.bundle` and `Scanners/Series/Absolute Series Scanner.py`.

> [!IMPORTANT]
> **Keep the `.plexmatch` files.** Plex reads them on every scan.

## ➕ Adding episodes later

A new episode outside season 1 in a `tvdb` show, such as `Show - 038.mkv`, has no hint and lands in season 1. Either:

- **re-run the script**, dry run then `-a`, which adds `ep: S02E38: Show - 038.mkv`, or
- **name the file the way Kizuna numbers it**: `Show - S02E38.mkv`.

Then run **Scan Library Files**. The same goes for `anidb` specials and trailers, named `S00Exx` with
[Kizuna's number](README.md#anidb-one-anidb-entry-per-show), and for a lone movie, named `S01E01`.

---

## 📘 What the script writes

### `anidb` rules

| Your ASS layout | The scanner reads | Action |
|---|---|---|
| `Show [anidb-23]/Show - 01.mkv` … `- 148.mkv`, `S01E05`, `Specials/Show - 01.mkv` | the right number | none |
| specials: `SP3` `Special 3` `OVA2` `OAD` | skipped | 🔧 `ep: S00E03: … SP3.mkv`. A bare `OVA`, `OAD`, or `Special` is `S00E01` |
| trailers: `PV` `PV2` `CM` `Trailer` `Teaser` `Promo` `Preview` | skipped | 🔧 `ep: S00E201: … PV.mkv`, `PV2` is `S00E202` |
| a movie: the **only** video in the folder, not counting specials, trailers, openings, and endings: `Movie (2016).mkv` | skipped | 🔧 `ep: S01E01: Movie (2016).mkv` |
| other videos without a number: `Movie Part A.mkv` next to `Movie Part B.mkv`, `Show - Recap.mkv` next to episodes | skipped | ✋ add a number, or write their hints [by hand](#-your-own-plexmatch-files) |
| openings and endings | made extras | none ([below](#openings-and-endings)) |
| HAMA `anidb.id`, `tvdb.id`… | ignored by Plex | ✋ rename the folder ([`.id` files](#hama-id-files)) |
| `tvshow.nfo` | ignored by Plex | ✋ put the id in the folder name: `Show [anidb-23]` |
| grouping folders, `Show/[2] Sequel/` | merged into one show | ✋ move each to the library root |
| folder offsets, `-s2e12` | not supported | ✋ write `ep:` hints by hand |
| `extras/`, hidden folders, Plex's extras names such as `Movie (2016)-trailer.mkv` | ignored by the script | none. Other folders, such as `Trailers/`, are planned |
| an episode or the only video whose name ends in a Plex extras suffix such as `-trailer` or `-scene`: `Show - 02 - Love-scene.mkv` | made an extra | ✋ rename it without the suffix |

<sub>🔧 the script does it &nbsp;·&nbsp; ✋ you do it</sub>

A file numbered ` - 13`, `E13`, `Ep 13`, `Episode 13`, or `S01E13` is an episode whatever its title says, so
`Show Ep 13 - Christmas Special.mkv` gets no hint. `Show 13 - Christmas Special.mkv`, numbered before the dash, is
planned as a special: rename it, or write its `ep:` line [by hand](#-your-own-plexmatch-files) first. Underscores
read as spaces: `[Group]_Show_-_SP3_[1080p].mkv` is `Show - SP3.mkv`.

> [!WARNING]
> Hints use `S00Exx`, never `SPxx`: Plex Media Server 1.43 leaves a file with an `SPxx` hint out of the library,
> though Plex's `.plexmatch` documentation allows it.

### Openings and endings

Plex makes openings and endings **extras** before it reads hints, so they get **none**. The script reports
[Kizuna's number](#openings-and-endings-with-variants) for each. [Which names Plex keeps](GUIDE.md#-openings-and-endings)
has the rules. Fix these by hand:

- ✋ **`Opening 1`, `Ending`:** rename to `OP1` or `ED1`.
- ✋ **`op1`, `ncop2`:** use capitals, `OP1` or `NCOP2`.
- ✋ **An episode with such a word**, `Show - 05 [ED fix].mkv`: rename it without the word, or put `S01E05` in the
  name.

Extras such as `NCOP1` can get a [readable title](GUIDE.md#readable-titles).

> [!TIP]
> **Want an opening as Kizuna's special instead?** Rename it without those words, such as `Show - Theme 1.mkv`, and
> add `ep: S00E101: Show - Theme 1.mkv` with the number the script reported.

### Openings and endings with variants

Each version of an opening or ending gets its own number in the
[season 0 blocks](README.md#anidb-one-anidb-entry-per-show), so a variant shifts every number after it:

| AniDB | Kizuna | Your file |
|---|---|---|
| Opening 1a | `S00E101` | `NCOP1a.mkv` |
| Opening 1b | `S00E102` | `NCOP1b.mkv` |
| Opening 2 | **`S00E103`** | `NCOP2.mkv` |
| Ending 1 | `S00E151` | `NCED1.mkv` |

Check the number the script reports. A file AniDB doesn't list gets none. `NCOP1`, where AniDB has
openings 1a and 1b, gets 1a's number with a warning.

> [!NOTE]
> The numbers need **Kizuna running with AniDB details** for the show, at [`-u`](#-command-line-reference). Without
> it, `OP1` and `ED2` get `S00E101` and `S00E152` from the name, and variants get none. If Kizuna sends opening and
> ending titles in a language other than English or Japanese, the script gives no numbers and says so. For the run, put `en` first in
> [`EPISODE_LANGS`](SETTINGS.md#-matching--titles), restart Kizuna, then set it back.

### HAMA `.id` files

**Plex never reads** HAMA's `anidb.id`, `tvdb.id`, `tvdb3.id`, `tmdb.id`, or `imdb.id`. For a folder without an id
tag, the script plans as if the tag were there and warns with the folder name to use:

```text
WARNING: …/Cowboy Bebop: anidb.id says [anidb-23], but Plex never reads .id files. Rename the folder to
"Cowboy Bebop [anidb-23]" before switching the library (the hints above assume that tag)
```

> [!IMPORTANT]
> **Rename those folders before step 4**, or Kizuna matches them by title. The hints stay valid.

`tvdb.id` becomes a plain [`[tvdb-…]`](#plain-tvdb-folders-per-season-numbers) tag, `tvdb3.id` a `[tvdb3-…]` one. A
folder that already has a tag ignores its `.id` file. With several, the first of `anidb`, `tvdb`, `tmdb`, and `imdb`
wins, with a warning.

### `tvdb` rules

Plex's scanner reads `Show [tvdb3-12345]/Show - 033.mkv` as **`S01E33`**, so every episode outside season 1 gets a
hint with its season and absolute number, `S02E26` and not `S02E01`:

```text
📁 Attack on Titan [tvdb3-267440]
   Attack on Titan - 01.mkv … - 25.mkv       ← season 1: no hints needed
   Attack on Titan - 26.mkv
   .plexmatch                                ← new:
     ep: S02E26: Attack on Titan - 26.mkv
```

- **Seasons** come from Kizuna, which needs a [TheTVDB key](SETTINGS.md#-accounts--keys).
- **Left alone:** files with `SxxEyy` in the name or in a `Season NN` folder, and Plex's extras names such as
  `Movie (2016)-trailer.mkv`. Rename an episode whose name ends in a Plex extras suffix such as `-trailer` or
  `-scene`.
- **Episode numbers** come from ` - 033`, `E33`, `Ep 33`, `Episode 33`, or a number at the end of the name, not from
  `[…]`, `(…)`, or `{…}` groups. The script reports a file with no number.
- **A lone unnumbered movie** gets `ep: S01E01`. Tag its folder `[anidb-…]`, not with the series' tag.
  [Movies and specials](GUIDE.md#-movies-and-specials) says why.
- **Specials** are only reported: add their `ep: S00Exx:` lines [yourself](#-your-own-plexmatch-files).

### Plain `tvdb` folders: per-season numbers

In `[tvdb-…]` folders, where HAMA started every season at 1, the script turns each per-season number into the
absolute one:

```text
📁 Attack on Titan [tvdb-267440]
   Attack on Titan - S02E01.mkv              → ep: S02E26: Attack on Titan - S02E01.mkv
   Season 03/Attack on Titan - 02.mkv        → ep: S03E39: Season 03/Attack on Titan - 02.mkv
   Attack on Titan - S00E01.mkv              ← specials keep TheTVDB's numbers
```

Only `SxxEyy` names and files in season folders are renumbered, so a half-converted show is fine. A number the
season doesn't have is reported.

> [!WARNING]
> - **An episode missing on TheTVDB shifts every later number** in its season. Compare a few files with TheTVDB.
> - **A per-season number that is also an absolute number of the same season counts as absolute.** With 12 episodes
>   in season 1 and 24 in season 2, `S02E13` gets no hint, though it's episode 25. Rename such files to the absolute
>   number, or add your own `ep:` lines.

### `auto` rules

With `-m auto`, each folder gets the rules the [`/auto` provider](README.md#auto-both-in-one-library) will pick, from
the first id tag in the folder name or a file name.

- **Without Kizuna**, only `[anidb-N]` folders are planned.
- **A tag still has to work in Plex:** one per show, for a [mode that is on](README.md#%EF%B8%8F-modes).

> [!IMPORTANT]
> **Tag your untagged folders.** In Plex, `/auto` also follows a show's existing HAMA GUID, which the script can't
> see: it plans an untagged folder with [`AUTO_DEFAULT`](SETTINGS.md#-matching--titles) instead. With a tag, Plex
> and the script pick the same mode.

## 📄 Your own `.plexmatch` files

The script only **adds `ep:` lines** at the end, and reads the rest as Plex does:

| You already have | The script |
|---|---|
| no `.plexmatch` | creates one with just its hints |
| `title:` / `show:`, `year:` in the show folder | uses them as the show's title and year, like Plex |
| `ep:` lines, yours or from an earlier run | **keeps them**, no hint for that file. Warns if Kizuna numbers it differently, about `ep: SPxx:` (use `S00Exx`), and about a name spelled differently: capitals, `./`, `\` |
| a `.plexmatch` saved as UTF-8 with BOM | warns: Plex may skip its first line. Save it without BOM |
| a video whose name or folder starts with a space | warns: Plex may not match its hint. Remove the space |
| `season:` in a subfolder | treats that folder as that season |
| `season:` other than 1 in the show folder | warns: every file without its own hint is read as that season |
| `tvdbid:`, `tmdbid:`, `imdbid:`, `guid:` in the show folder | ⚠️ warns and ignores them: put the id in the folder name |
| `pattern:` / `pt:`, in any folder of the show | ⚠️ **skips the show**: it can't tell which files a pattern numbers |

## 💻 Command-line reference

```text
kizuna-migrate.sh [-m anidb|tvdb|auto] [-u URL] [-a] LIBRARY
# options go before LIBRARY; -h prints this
```

| Option | Meaning | Default |
|---|---|---|
| `-m` | mode: `anidb`, `tvdb`, or `auto` | `anidb` |
| `-u` | Kizuna's address, needed by `tvdb`, by `auto` except for `[anidb-N]` folders, and by `anidb` for opening and ending numbers | `$KIZUNA_URL`, else `http://localhost:32600` |
| `-a` | write the plan | off: dry run |

- **It only writes `.plexmatch` files** in show folders, never one that is a symlink: it lists that file's hints for
  you to add.
- **Every folder in `LIBRARY` is a show**, except hidden ones. Loose videos in `LIBRARY` are ignored. It reads
  `mkv`, `mp4`, `avi`, `m4v`, `ts`, `m2ts`, `wmv`, `mov`, `webm`, `ogm`, `flv`, and `mpg` files up to 6 levels below a
  show folder, except in `extras/` and hidden subfolders, and follows symlinks as Plex does.
- **Running it twice changes nothing.** After you add episodes, it only adds their hints.
