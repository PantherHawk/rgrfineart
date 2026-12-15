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

# No-op when the DB already exists, or when no backup exists yet (first deploy).
/app/litestream restore -if-db-not-exists -if-replica-exists -config /etc/litestream.yml "$DB"

exec /app/litestream replicate -config /etc/litestream.yml -exec /app/rgr
