#!/bin/sh
# Production entrypoint: restore the SQLite DB from R2 if the volume is empty,
# then run the app under Litestream, which streams WAL changes back to R2.
#
# Starts as root only to fix ownership of the Fly volume (mounted root-owned),
# then drops to the unprivileged `rgr` user. Everything below runs as `rgr`.
set -eu

if [ "$(id -u)" = "0" ]; then
  chown -R rgr:rgr /data
  exec su-exec rgr:rgr "$0" "$@"
fi

DB="${DB_PATH:-/data/rgr.db}"
APP="${APP_BIN:-/app/rgr}"
LITESTREAM="${LITESTREAM_BIN:-/app/litestream}"
CONFIG="${LITESTREAM_CONFIG:-/etc/litestream.yml}"

# Without somewhere to back up to, production must not start. Staging holds
# only sample data, so it may run before R2 is set up.
if [ -z "${R2_ACCOUNT_ID:-}" ] || [ -z "${LITESTREAM_ACCESS_KEY_ID:-}" ] || [ -z "${LITESTREAM_SECRET_ACCESS_KEY:-}" ]; then
  if [ "${APP_ENV:-}" != "staging" ]; then
    echo "run.sh: set R2_ACCOUNT_ID, LITESTREAM_ACCESS_KEY_ID and LITESTREAM_SECRET_ACCESS_KEY" >&2
    exit 1
  fi
  echo "run.sh: R2 is not set up; running staging without backups" >&2
  exec "$APP"
fi

# No-op when the DB already exists, or when no backup exists yet (first deploy).
"$LITESTREAM" restore -if-db-not-exists -if-replica-exists -config "$CONFIG" "$DB"

exec "$LITESTREAM" replicate -config "$CONFIG" -exec "$APP"
