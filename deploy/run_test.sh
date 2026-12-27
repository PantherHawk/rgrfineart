#!/bin/sh
# Exercises deploy/run.sh with a real Litestream and a file replica.
# Usage: LITESTREAM_BIN=/path/to/litestream sh deploy/run_test.sh
set -eu
: "${LITESTREAM_BIN:?set LITESTREAM_BIN to a litestream 0.3 binary}"
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
mkdir "$work/bin" "$work/first" "$work/second"
# run.sh drops privileges when it is root; pretend to be an ordinary user.
printf '#!/bin/sh\necho 1000\n' >"$work/bin/id"
# The fake app writes a row the first time, reads it back afterwards.
cat >"$work/bin/app" <<'APP'
#!/bin/sh
python3 -I - "$DB_PATH" <<'PY'
import sqlite3, sys, time
db = sqlite3.connect(sys.argv[1])
db.execute("pragma journal_mode=wal")
db.execute("create table if not exists t(x)")
if not db.execute("select 1 from t").fetchone():
    db.execute("insert into t values (42)")
db.commit()
print("app ran, row =", db.execute("select x from t").fetchone()[0])
time.sleep(3)
PY
APP
chmod +x "$work/bin/id" "$work/bin/app"
for n in first second; do
  printf 'dbs:\n  - path: %s\n    replicas:\n      - type: file\n        path: %s\n' "$work/$n/rgr.db" "$work/replica" >"$work/$n.yml"
done

run() { # run <env> <db dir> <r2 account>
  env PATH="$work/bin:$PATH" APP_ENV="$1" DB_PATH="$work/$2/rgr.db" APP_BIN="$work/bin/app" \
    LITESTREAM_CONFIG="$work/$2.yml" R2_ACCOUNT_ID="$3" LITESTREAM_ACCESS_KEY_ID="$3" \
    LITESTREAM_SECRET_ACCESS_KEY="$3" sh "$here/run.sh" 2>&1
}
fail() { echo "FAIL: $1"; echo "$out"; exit 1; }

out=$(run production first "") && fail "production without backup settings must not start"
case $out in *"app ran"*) fail "production started without backups" ;; esac

out=$(run staging first "") || fail "staging without backup settings must start"
case $out in *"without backups"*"app ran"*) ;; *) fail "staging should warn, then run" ;; esac

out=$(run production first x) || fail "replicating run failed"
out=$(run production second x) || fail "restoring run failed"
[ -s "$work/second/rgr.db" ] || fail "nothing was restored"
case $out in *"row = 42"*) ;; *) fail "restored database lost the row" ;; esac
echo "ok: run.sh"
