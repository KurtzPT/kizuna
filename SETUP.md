<div align="center">

<a href="README.md"><img src="assets/logo.png" alt="Kizuna logo" width="72"></a>

# Kizuna · Setup

**From zero to a matched anime library in four steps.**

[Home](README.md) &nbsp;·&nbsp; **Setup** &nbsp;·&nbsp; [Guide](GUIDE.md) &nbsp;·&nbsp; [Settings](SETTINGS.md) &nbsp;·&nbsp; [Mapping](MAPPING.md) &nbsp;·&nbsp; [Migration](MIGRATION.md)

<sub>On this page: [Before you start](#-before-you-start) · [1. Keys](#-1-get-your-keys) · [2. Run](#-2-run-kizuna) · [3. Plex](#-3-register-kizuna-in-plex) · [4. Library](#-4-point-a-library-at-it) · [Troubleshooting](#-troubleshooting)</sub>

</div>

---

## 📋 Before you start

- **Plex Media Server 1.43 or newer**
- **Docker**: Compose, plain Docker, or Unraid
- **A host Plex can reach** on port 32600
- **A free AniDB account, a TheTVDB key, or both**. [Step 1](#-1-get-your-keys) says where to get them

> [!TIP]
> **Coming from HAMA + Absolute Series Scanner?** Do steps 1–3, then follow [MIGRATION.md](MIGRATION.md), which
> says when to do step 4.

## 🔑 1. Get your keys

| Source | Setting | Where to get it | Needed for |
|---|---|---|---|
| **AniDB** | `ANIDB_CLIENT` | [anidb.net](https://anidb.net) → *Settings → Client → Add client*, protocol **HTTP** | `/anidb`, and details and episode titles in every mode |
| **TheTVDB** | `TVDB_API_KEY` (v4), and `TVDB_PIN` for a user-supported key, or a legacy `TVDB_LEGACY_API_KEY` | [thetvdb.com](https://thetvdb.com/api-information) | `/tvdb` |
| **TheMovieDb** | `TMDB_API_KEY` | [themoviedb.org](https://www.themoviedb.org/settings/api) | optional: more details and art |
| **MyAnimeList** | `MAL_CLIENT_ID` | [myanimelist.net/apiconfig](https://myanimelist.net/apiconfig) | optional: more details |
| **Anime News Network** | – | no key | – |
| **Plex** | `PLEX_TOKEN` | [your account's token](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/) | optional: [Plex's own metadata](GUIDE.md#-plex-as-a-source), and readable opening and ending titles with `PLEX_URL` |

[SETTINGS.md](SETTINGS.md#-accounts--keys) describes each key.

> [!IMPORTANT]
> **TheTVDB's PIN.** A user-supported v4 key needs your subscriber PIN, from your TheTVDB account page, in
> `TVDB_PIN`, or TheTVDB [rejects it](GUIDE.md#sources-and-keys). With any other key, leave `TVDB_PIN` unset.

## 🐳 2. Run Kizuna

Kizuna keeps its settings file `kizuna.env`, its logs, and its reports in one **data folder**.

> [!WARNING]
> Kizuna has **no login**. Never forward port 32600 to the internet.
> [How Kizuna is protected](SECURITY.md#%EF%B8%8F-how-kizuna-is-protected).

### Docker Compose or plain Docker

1. **Create the data folder**, writable for Kizuna's user `1000:1000`, not root.
2. **Add the settings file:** copy [`.env.sample`](.env.sample) into it as `kizuna.env`, with your keys from
   [step 1](#-1-get-your-keys).
3. **Start it:** download [`compose.yml`](compose.yml), and replace `/change/me` in it with your data folder.
   Then run `docker compose up -d`. To use plain Docker instead, run the command below.

<details>
<summary><b>Plain Docker command</b></summary>

```bash
docker run -d --name kizuna \
  --restart unless-stopped --stop-timeout 35 \
  --user 1000:1000 \
  --read-only --cap-drop ALL --security-opt no-new-privileges:true \
  -p 32600:32600 \
  -v /change/me:/data \
  ghcr.io/kurtzpt/kizuna:latest
```

</details>

### Unraid

> [!IMPORTANT]
> Unraid runs Kizuna as **`nobody:users`**, user 99 and group 100, not as `1000:1000`. Keep that owner.

1. **Create the data folder:** a `kizuna` folder in the `appdata` share. The share gives it that owner.
2. **Add the settings file:** copy [`.env.sample`](.env.sample) into it as `kizuna.env`, with your keys from
   [step 1](#-1-get-your-keys).
3. **Add the template:** save [`unraid/kizuna.xml`](unraid/kizuna.xml) as `my-kizuna.xml` in the
   `config/plugins/dockerMan/templates-user` folder of the `flash` share.
4. **Start it:** open **Docker → Add Container**. Under **Template**, pick **kizuna**, then click **Apply**.

### Choosing a version

Every setup runs `:latest`. To change it, edit the tag after `:` under `image:` in `compose.yml`, on the last line
of `docker run`, or in **Repository** in Unraid's container settings.

| Tag | Use it |
|---|---|
| **`:latest`** | the newest stable release |
| `:1.2.3`, `:1.2` | to stay on one version |
| `:1.2.3-beta.1` | to test a pre-release |
| `:dev` | to try fixes early. It may break |

### Check that it's up

From Plex's machine, open `http://<kizuna-host>:32600/health`:

| Answer | Means |
|---|---|
| `"status":"ok"` | ✅ ready |
| `"status":"starting"` | wait a few seconds, longer the first time. If it stays there, check that Kizuna can reach GitHub |
| `"status":"degraded"` | the id mapping lists didn't download. Check that Kizuna can reach GitHub |
| `403` | refused: see [access](SETTINGS.md#%EF%B8%8F-access) |
| no answer | wrong address, a firewall, or Kizuna [didn't start](#kizuna-doesnt-start) |

> [!IMPORTANT]
> **Plex in Docker?** There, `localhost` is the Plex container. Use the host's LAN IP, or `http://kizuna:32600`
> with both containers on one Docker network.

### Changing settings

- **Edit `kizuna.env`, then restart the container.** [All settings](SETTINGS.md).
- **Keep the file private:** only Kizuna's user needs to read it.

> [!TIP]
> **For a quick test, set a variable on the container**, such as `LOG_LEVEL=debug`. Use `environment:` in
> `compose.yml`, `-e` with `docker run`, or the Unraid template. A container variable wins over the same name in
> `kizuna.env`, even when the container variable is empty.

## 🔌 3. Register Kizuna in Plex

In Plex Web, open **Settings → Metadata Agents**.

1. **Add Provider** with the URL for your library's [mode](README.md#%EF%B8%8F-modes):

   | URL | Shows up as | For |
   |---|---|---|
   | `http://<host>:32600/anidb` | Kizuna (AniDB) | each season its own show, episodes 1…n |
   | `http://<host>:32600/tvdb` | Kizuna (TVDB) | one show per series, with TVDB seasons |
   | `http://<host>:32600/auto` | Kizuna (Auto) | both, mixed in one library |

2. **Add Agent**, such as *Kizuna Anime*, with these providers in order:

   | # | Provider | What it does |
   |---|---|---|
   | 1 | **Kizuna**, the provider above | matching and all metadata, always first |
   | 2 | **Plex Local Media** (optional) | uses your own `poster.jpg`, `fanart.jpg`, `theme.mp3`, and subtitles |

> [!TIP]
> **Libraries in different modes?** Add one provider and one agent per mode, such as *Kizuna AniDB* with `/anidb`.
> Give each agent only one Kizuna provider: the modes number episodes differently. One Kizuna container serves every
> mode.

## 📚 4. Point a library at it

> [!WARNING]
> **Changing an existing library's agent makes Plex re-match every show.** Back up the Plex database first.

1. **Pick your title languages and sources now:** set `TITLE_LANGS`, `EPISODE_LANGS`, and the
   [source lists](SETTINGS.md#-sources-per-field), such as `POSTER_SOURCES`, in `kizuna.env`, then restart Kizuna.
   A change after the first scan shows only after **Refresh All Metadata**.
2. In **Manage Library → Edit → Advanced**, set:

   | Field | Value |
   |---|---|
   | **Scanner** | `Plex TV Series`. Legacy scanners, such as Absolute Series Scanner, don't work |
   | **Agent** | the agent from step 3 |

3. Save, then run **Scan Library Files** and **Refresh All Metadata**.

[AniDB's details come in over time](GUIDE.md#-anidb-fair-use). Kizuna never refreshes Plex itself, so run
**Refresh All Metadata** again later to see them.

---

## 🧰 Troubleshooting

Start with Kizuna's [log](GUIDE.md#-logs).

### Kizuna doesn't start

| Log says | Fix |
|---|---|
| `port 32600 is already in use`, or Docker says *port is already allocated* | Stop the other program, often a second Kizuna, or change the host port: the first number in `32600:32600`, or **Port** on Unraid |
| `no mode can build shows` | Set `ANIDB_CLIENT` or a TheTVDB key, as in [step 1](#-1-get-your-keys). Already set? The `settings file` log line shows which file Kizuna read, and the `no settings file` line shows where it looked |
| `holds a character it can't have` | Remove quotes, a comment, or stray text around the value of the setting the message names. A value can hold only letters, digits, and `-` `.` `_` `~` |
| `ANIDB_CLIENTVER is not a whole number` | Set your AniDB client's registered version, such as `1` |
| `can't read the settings file` | Let Kizuna's user read `kizuna.env`, or fix the file `KIZUNA_CONFIG` names |

`can't write the log file`: Kizuna runs, but the data folder isn't writable. Until you fix it, Kizuna keeps nothing
it downloads: shows can lose AniDB's details, AniDB's daily limit gets used up, and a restart can make Kizuna break
AniDB's limits and get your IP banned. Fix the folder's owner as in [step 2](#-2-run-kizuna), then restart Kizuna
once. Until then, read its messages with `docker logs kizuna`.

### Plex can't reach Kizuna

| You see | Fix |
|---|---|
| `/health` isn't `ok`, or Plex can't add the provider | [Check that it's up](#check-that-its-up), including *Plex in Docker* |
| Log: `refused a request from an address outside ALLOW_FROM` | Add the logged address to [`ALLOW_FROM`](SETTINGS.md#%EF%B8%8F-access) |
| Log: `refused a request for an unknown host name` | Add the domain name to [`ALLOWED_HOSTS`](SETTINGS.md#%EF%B8%8F-access) |

### A show doesn't match or lacks details

No match or the wrong show, missing episodes or summaries, or the wrong season: see
[metadata problems](GUIDE.md#-metadata-problems).

**Still stuck?** [Open an issue](CONTRIBUTING.md#-reporting-a-problem).
