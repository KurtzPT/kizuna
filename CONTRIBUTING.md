<div align="center">

<a href="README.md"><img src="assets/logo.png" alt="Kizuna logo" width="72"></a>

# Kizuna · Contributing

**Bug fixes, mapping fixes, new features, and docs are all welcome.**

[Home](README.md) &nbsp;·&nbsp; [Setup](SETUP.md) &nbsp;·&nbsp; [Guide](GUIDE.md) &nbsp;·&nbsp; [Settings](SETTINGS.md) &nbsp;·&nbsp; [Mapping](MAPPING.md) &nbsp;·&nbsp; [Migration](MIGRATION.md)

<sub>On this page: [Issues](#-reporting-a-problem) · [Development setup](#%EF%B8%8F-development-setup) · [Rules](#-ground-rules) · [Checks](#-checks) · [Pull requests](#-pull-requests) · [Code map](#%EF%B8%8F-code-map)</sub>

</div>

---

## 🐛 Reporting a problem

Not writing code? Open an [issue](https://github.com/KurtzPT/kizuna/issues/new/choose) and pick the template that
fits. **Check the troubleshooting tables first:** [setup](SETUP.md#-troubleshooting) and
[metadata](GUIDE.md#-metadata-problems). The wrong-metadata form asks for the folder and file names, your mode, and a
`LOG_LEVEL=debug` excerpt for that one show, as [Logs](GUIDE.md#-logs) describes. Keys and Plex tokens are already `***` in the
logs, but remove any paths you don't want public.

**A show maps to the wrong TVDB season or episode?** The mapping usually comes from
[Anime-Lists](https://github.com/Anime-Lists/anime-lists), not from Kizuna's code. Fix it for yourself right away with
[`anime-list-custom.xml`](MAPPING.md), and send the fix upstream so it's fixed for everyone.

> [!IMPORTANT]
> **Security problems never go in a public issue.** Follow [SECURITY.md](SECURITY.md).

## 🛠️ Development setup

**You need:** Go, at the version in [`go.mod`](go.mod) or newer. These are optional, for some of the
[checks](#-checks):

- Docker
- [ShellCheck](https://www.shellcheck.net)
- jq and Node, for the script tests
- Java 8 or newer and curl, for the AniDB model check

Fork the repository, then work from the **`dev`** branch, where all new work lands:

```bash
git clone -b dev https://github.com/<you>/kizuna.git
cd kizuna
go test ./...
go build -o kizuna ./cmd/kizuna
```

Run it locally against a scratch data folder. Every setting can be an environment variable: see
[SETTINGS.md](SETTINGS.md).

```bash
DATA_DIR=./data ANIDB_CLIENT=<your client> TVDB_API_KEY=... TMDB_API_KEY=... ./kizuna
curl http://localhost:32600/health
```

Or build the image, which runs the tests first:

```bash
docker build -t kizuna .
```

> [!WARNING]
> **Mind AniDB while developing.** Use your own registered client name, and don't loop refreshes or bulk-scan a big
> library against AniDB: the [fair-use limits](GUIDE.md#-anidb-fair-use) are per IP, and a ban hits your Plex too.
> The tests never call a real service, so `go test` is always safe.

## 📐 Ground rules

| | Rule | Why |
|---|---|---|
| 🪶 | **Standard library only.** No new modules in `go.mod` | one static binary, a ~10 MB image, nothing to audit |
| 🤝 | **Don't touch the AniDB fair-use limits** in `internal/sources/anidb_fairuse.go` | they're fixed on purpose: breaking them gets users' IPs banned |
| 🌐 | **Every outside request goes through `internal/fetch`.** The one exception: the calls to the user's own Plex server in `internal/plex` (not cached, not throttled, `PUT`) | one place for caching, throttling, redaction, and disk cleanup |
| 🔒 | **Never log or return a secret.** New keys or tokens must be redacted by `fetch.Redact` | logs get pasted into public issues |
| 🛡️ | **Keep the access checks** (`ALLOW_FROM`, `ALLOWED_HOSTS`) on every route | Kizuna has no login, see [SECURITY.md](SECURITY.md) |
| 🧪 | **Tests stay offline**: fixtures and `httptest`, never a real API | CI and contributors have no keys |
| ⏱️ | **Tests wait for the event, never sleep or poll**, as the `internal/lint` failure names | a test that waits on the clock passes or fails with the machine's speed |
| 🧯 | **Every goroutine recovers its own panic**, through the helpers the `internal/lint` failure names | a panic on any goroutine ends Kizuna for every show |
| 💾 | **Files are written through `fetch.WriteFile` / `fetch.Rename`**, as the `internal/lint` failure names | a crash or a reader mid-write leaves half a file |
| ✍️ | **A file users edit is named `<name>.env`, `<name>.conf`, or `<name>-custom.<ext>`, and its parser runs through `handedit.Check`** in a test, as the `internal/lint` failure names | editors add a byte order mark or CRLF, and one huge number once hung the daily load |
| 🎛️ | **Tests set every setting they read** (`t.Setenv`), or clear them all in `TestMain`: a machine's settings must not change a result | the suite passes on every machine, and CI runs it again with every setting at an odd value |
| 📏 | **Non-test Go files stay at or under 1,000 lines.** The `internal/lint` failure says what to move out | a short file is quicker to read and review |
| 📖 | **Docs and code change together.** Update the doc that describes what you change ([where](#%EF%B8%8F-code-map)) | the docs are the only manual |
| 🔢 | **Leave the Go version alone.** Upgrades to `go.mod` and the `Dockerfile` are automated | keeps your pull request to one change |

`internal/mapping/docs_examples_test.go` holds a copy of each `anime-list-custom.xml` example in
[MAPPING.md](MAPPING.md), and `internal/imdb/fixes_test.go` a copy of its `imdb-custom.conf` example. If you change
one, change the other.

**Style:** `gofmt`, small packages under `internal/`, comments that say *why*. Docs follow the existing files: short
sentences, tables over long paragraphs, examples with real anime.

## ✅ Checks

CI ([`ci.yml`](.github/workflows/ci.yml)) runs these on every pull request. Run them before you push:

```bash
gofmt -l .                       # must print nothing (fix with gofmt -w .)
go vet ./...
GOOS=windows go vet ./...        # Kizuna also builds for Windows and macOS
GOOS=darwin go vet ./...
go tool -modfile=tools/go.mod staticcheck ./...   # the version CI runs
go tool -modfile=tools/go.mod govulncheck ./...
go test -race -count=1 ./...
bash scripts/hostile-env.sh go test -count=1 ./...   # the same tests with every setting at an odd value
go test -count=1 ./internal/provider   # allocation budgets (TestReportsOffAllocs skips itself under -race)
for f in scripts/*.sh; do bash -n "$f"; done
shellcheck --severity=warning scripts/*.sh
bash scripts/kizuna-migrate_test.sh   # the migration script's behaviour tests (offline)
bash scripts/ghcr-cleanup_test.sh     # the image cleanup script's (offline, needs jq)
bash scripts/dev-image_test.sh        # when :dev is published, and the image's file list (offline, needs jq)
node scripts/report-page_test.js      # the match report page's script (offline, plain Node)
bash scripts/model.sh                 # the AniDB call model (about 1 min; downloads TLC once)
```

Run the allocation budgets on the whole `internal/provider` package, as CI does. After the package's other tests,
`TestReportsOffAllocs` counts one allocation more than alone, so a run of that test alone can pass where CI fails.

`go test` includes `internal/lint`, the repository's own rules. A failure there names the fix, and
`//lint:allow <rule>: <why>` on the line is the way to make a deliberate exception.

CI also does these, on every pull request:

- Fuzzes each parser for 20 seconds, each `Fuzz*` test in its own job. `go test` runs their seeds.
- Runs [actionlint](https://github.com/rhysd/actionlint) and [zizmor](https://docs.zizmor.sh) on the workflows, and
  CodeQL.
- Builds the `amd64` and `arm64` images in the [`docker`](.github/workflows/docker.yml) workflow, without publishing
  anything.

A fuzz crash prints the input that caused it. Add it under `testdata/fuzz/<FuzzName>/` with the fix, so it stays a
test. Fuzzing uses every CPU core: `-parallel=2` keeps a desktop usable.

## 🔀 Pull requests

1. **Something big?** Open an issue first, so the idea can be agreed on before you write it.
2. Branch from **`dev`** and open the pull request **against `dev`**, not `main`. `main` only holds released
   versions. Keep it to **one change**, and add or update tests for it.
3. Run the [checks](#-checks).
4. Write the pull request **title for users**, as the line the release notes will show, and the **body as the why**.
   Pull requests are squash-merged, so the title and body become the commit.
5. Link the issue it fixes (`Fixes #123`).

By contributing, you agree that your work is released under the [GPL-3.0](LICENSE), like the rest of Kizuna.

## 🗺️ Code map

```text
cmd/kizuna/main.go              start-up, list and IMDb refresh, "kizuna health" (Docker healthcheck)
internal/config                 settings: environment variables and the settings file
internal/fetch                  HTTP, disk cache, throttling, free-space cleanup (all sources)
internal/logfile                daily log file, old days deleted
internal/anidb                  offline AniDB title list: search and title-language picking
internal/imdb                   IMDb's daily files: download, index, episode matching (`imdb` in SCORE_SOURCES), imdb-custom.conf
internal/mapping                AniDB ⇄ TVDB/TMDB/IMDb/MAL/AniList/Kitsu/ANN ids (Anime-Lists, Fribb)
internal/sources                AniDB HTTP API (fair use), TheTVDB v4 + v3, TheMovieDb, MAL, ANN, Plex's metadata service
internal/provider               modes, matching, show model, Plex JSON, HTTP routes
internal/plex                   opening and ending titles, set through Plex's API (PLEX_URL)
internal/report                 match reports (MATCH_REPORTS): an HTML page per show
internal/lint                   the repository's own rules, run by go test
internal/handedit               the test every parser of a file users edit runs (Ground rules)
scripts/report-page_test.js     the report page's tests, on fixture pages in scripts/testdata/report
scripts/kizuna-migrate.sh       .plexmatch hints for existing libraries (not in the image)
scripts/kizuna-migrate_test.sh  its behaviour tests: sources it, runs it on a fixture library
scripts/ghcr-cleanup.sh         deletes old image builds from the registry (run by a workflow)
scripts/dev-image.sh            whether a push to dev publishes :dev (run by ci and docker)
scripts/hostile-env.sh          runs a command with every setting at an odd value (ci runs the tests with it)
tools/                          the versions of the tools CI runs (staticcheck, govulncheck, actionlint, zizmor)
model/AniDBCalls.tla            TLA+ model of an AniDB call, from the fair use check to its outcome
model/covered.sum               the Go code the model stands for, hashed: covered_test.go fails when any of it changes
scripts/model.sh                checks it with TLC: today's code passes; past bugs (model/replay), dropped defences
                                (model/defence) and open findings (model/findings, when there are any) fail
.github/workflows               CI, CodeQL, image builds and publishing, dependency and Go updates
.github/actions/build-image     the image build both jobs of docker.yml share
Dockerfile                      the image: runs the tests, then builds a static binary
.dockerignore                   what goes into the image: an allowlist, also read by dev-image.sh
compose.yml, unraid/kizuna.xml  the Docker Compose and Unraid templates SETUP.md uses
```

| To add… | Start in |
|---|---|
| a setting | `internal/config`, then [`.env.sample`](.env.sample) (a test checks that it lists every setting) and [SETTINGS.md](SETTINGS.md) |
| a matching or metadata rule | `internal/provider`, then [README.md](README.md) (the summary), [GUIDE.md](GUIDE.md) (matching in detail, what a user sees), [MAPPING.md](MAPPING.md#-how-episodes-are-paired) (pairing) or [SETTINGS.md](SETTINGS.md) (what a user sets) |
| a metadata source | `internal/sources`, then the per-field source order in `internal/provider/fields.go` (a score source: `internal/provider/scores.go`, and IMDb's episodes: `internal/imdb` and `internal/provider/imdb_match.go`) |
| a change to when AniDB is called | `internal/sources/anidb_fairuse.go`, then the action that stands for that code in `model/AniDBCalls.tla` (`bash scripts/model.sh`), then `go test ./model -run TestCovered -update` |
| an id prefix like `[anidb-…]` | `internal/provider/match.go` |
| something to the match reports | What a report records: `internal/provider/report.go`. An episode value's source is noted where the value is set, an image's source in `art.go`, and a show item value's source at the end of the build. The page: `internal/report/page.html`, one file with its styles and script. `scripts/report-page_test.js` tests it |
| a migration rule | `scripts/kizuna-migrate.sh`, then [MIGRATION.md](MIGRATION.md) |
