#!/usr/bin/env bash
# Run from an unprivileged account with PostgreSQL tools on PATH and webui/dist built.
set -euo pipefail
cd "$(dirname "$0")/.."
# Short private socket path also fits macOS's Unix socket limit.
d=$(mktemp -d /tmp/checkin-pg.XXXXXXXX)
cleanup() {
  if [[ -f "$d/data/postmaster.pid" ]]; then
    pg_ctl -D "$d/data" -m fast -w stop || return 1
  fi
  rm -rf -- "$d"
}
trap cleanup EXIT
unset PGSERVICE PGHOSTADDR PGOPTIONS
export PGHOST="$d" PGPORT=55249 PGDATABASE=postgres PGUSER="$(id -un)"
initdb -D "$d/data" -A trust -E UTF8 --locale=C >"$d/init.log"
pg_ctl -D "$d/data" -o "-k $d -h '' -p $PGPORT" -l "$d/log" -w start
for f in db/migrations/*.up.sql; do
  psql -X -q -v ON_ERROR_STOP=1 -f "$f" >/dev/null
done
export TEST_DATABASE_URL="postgres:///postgres?host=$PGHOST&port=$PGPORT"
if (($# == 0)); then set -- ./...; fi
go test -count=1 -p 1 "$@"