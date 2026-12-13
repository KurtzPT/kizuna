#!/usr/bin/env bash
# Prints NAME=value for every setting Kizuna reads, each set to an odd value
# that would change behaviour if a test read it from the machine's
# environment (CONTRIBUTING.md, "Rules": tests set what they read). ci's go
# job runs the whole suite with these exported. The names come from
# .env.sample, which TestEnvSampleMatchesSettings keeps equal to the settings
# the code reads, so a new setting is covered without a change here; one with
# no case below gets the junk value, which exercises the invalid path.
#   usage: bash scripts/hostile-env.sh [path/to/.env.sample]
set -euo pipefail

sample=${1:-$(dirname "$0")/../.env.sample}

names=$(sed -En 's/^(# ?)?([A-Z][A-Z0-9_]*)=.*/\2/p' "$sample")
if [ -z "$names" ]; then
  echo "hostile-env: no setting found in $sample" >&2
  exit 1
fi

for name in $names; do
  case $name in
    # the opposite of every default: on where it is off, off where it is on
    TITLE_OFFICIAL_ONLY | CAST_PHOTOS_FROM_PLEX | CREW_PHOTOS_FROM_PLEX | ART_ALL_SOURCES | MATCH_REPORTS) v=true ;;
    SEASON_ART_FALLBACK) v=false ;;
    *_SOURCES | EPISODE_TITLES) v=none ;;
    MIN_SCORE) v=0 ;;
    AUTO_DEFAULT) v=tvdb ;;
    TITLE_LANGS | EPISODE_LANGS | ORIGINAL_TITLE_LANGS) v=de,none ;;
    RATING_COUNTRY) v=JP ;;
    ANIDB_CLIENT) v=hostile-client ;;
    ANIDB_CLIENTVER) v=99 ;;
    *_API_KEY | *_TOKEN | *_PIN | MAL_CLIENT_ID) v=hostile-key ;;
    PLEX_URL) v=http://127.0.0.1:1 ;;
    PLEX_TLS_NAME) v=hostile.invalid ;;
    PORT) v=1 ;;
    LISTEN) v=127.0.0.1:1 ;;
    # a folder that is not there and can't be made, as a read-only one would be
    DATA_DIR) v=/nonexistent/kizuna-hostile ;;
    ALLOW_FROM) v=any ;;
    ALLOWED_HOSTS) v=hostile.invalid ;;
    CACHE_MIN_FREE | CACHE_FREE_TARGET) v=999TB ;;
    # owner digit 0: valid, and strict enough to break any file a test makes
    UMASK) v=0077 ;;
    LOG_LEVEL) v=debug ;;
    LOG_RETENTION_DAYS) v=1 ;;
    TZ) v=Pacific/Chatham ;;
    *) v=hostile ;;
  esac
  printf '%s=%s\n' "$name" "$v"
done
