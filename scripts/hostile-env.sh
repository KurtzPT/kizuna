#!/usr/bin/env bash
# Runs a command with every setting Kizuna reads set to an odd value, so a
# test that reads the machine's environment fails (CONTRIBUTING.md, "Ground
# rules"). With no command, prints the NAME=value lines instead.
# The names come from .env.sample, parsed as config.SampleNames does. A name
# with no case below stops the script: add its odd value.
#   usage: bash scripts/hostile-env.sh [command [args]]
#   env:   SAMPLE=path to another .env.sample
set -euo pipefail

sample=${SAMPLE:-$(dirname "$0")/../.env.sample}

names=$(LC_ALL=C sed -En 's/^(# ?)?([A-Z][A-Z0-9_]*)=.*/\2/p' "$sample" | LC_ALL=C sort -u)
if [ -z "$names" ]; then
  echo "hostile-env: no setting found in $sample" >&2
  exit 1
fi

# KIZUNA_CONFIG is read from the environment only, so .env.sample lacks it
pairs=()
while IFS= read -r name; do
  case $name in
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
    # not creatable, even as root
    DATA_DIR) v=/dev/null/kizuna-hostile ;;
    ALLOW_FROM) v=any ;;
    ALLOWED_HOSTS) v=hostile.invalid ;;
    CACHE_MIN_FREE | CACHE_FREE_TARGET) v=999TB ;;
    UMASK) v=0077 ;;
    LOG_LEVEL) v=debug ;;
    LOG_RETENTION_DAYS) v=1 ;;
    TZ) v=Pacific/Chatham ;;
    KIZUNA_CONFIG) v=/no/such/dir/kizuna.env ;;
    *)
      echo "hostile-env: no odd value for $name: add one here" >&2
      exit 1
      ;;
  esac
  pairs+=("$name=$v")
done <<EOT
$names
KIZUNA_CONFIG
EOT

if [ $# -eq 0 ]; then
  printf '%s\n' "${pairs[@]}"
else
  exec env "${pairs[@]}" "$@"
fi
