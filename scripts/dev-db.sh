#!/usr/bin/env bash
# Start a throwaway local PostgreSQL 16 cluster for development and tests.
# Data lives in .dev/pg; listens on 127.0.0.1:${GNC_PG_PORT:-5433} with trust auth.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PGBIN="${PGBIN:-/usr/lib/postgresql/16/bin}"
PORT="${GNC_PG_PORT:-5433}"
DATA="$ROOT/.dev/pg"
RUN_AS=""
if [ "$(id -u)" = "0" ]; then
  id postgres >/dev/null 2>&1 || useradd -r -m postgres
  RUN_AS="runuser -u postgres --"
  mkdir -p "$ROOT/.dev" && chown postgres "$ROOT/.dev"
fi
if [ ! -f "$DATA/PG_VERSION" ]; then
  mkdir -p "$DATA"; [ -n "$RUN_AS" ] && chown postgres "$DATA"
  $RUN_AS "$PGBIN/initdb" -D "$DATA" -U postgres --auth=trust -E UTF8 >/dev/null
fi
if ! "$PGBIN/pg_isready" -h 127.0.0.1 -p "$PORT" >/dev/null 2>&1; then
  $RUN_AS "$PGBIN/pg_ctl" -D "$DATA" -l "$DATA/server.log" -o "-p $PORT -k /tmp -c listen_addresses=127.0.0.1" -w start >/dev/null
fi
"$PGBIN/pg_isready" -h 127.0.0.1 -p "$PORT"
