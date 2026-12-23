#!/usr/bin/env bash
# Local development stack: PostgreSQL, VictoriaMetrics, snmpsim (five
# simulated vendors), a fake RouterOS API router and GNC NMS itself, seeded
# with demo tenants, 30 days of availability history (dev-history.sql) and
# 30 days of rising metrics for the capacity forecast (dev-metrics.py).
#
#   scripts/dev-stack.sh          start everything (idempotent)
#   scripts/dev-stack.sh stop     stop what this script started
#   scripts/dev-stack.sh status   show what is running
#
# Everything lives in .dev/ (git-ignored). Override with env vars:
#   GNC_DEV_PORT (8080), GNC_PG_PORT (5433), GNC_VM_VERSION (v1.158.0),
#   GNC_POLL_INTERVAL (30s), GNC_DEV_REBUILD=1 to rebuild UI and binary.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DEV="$ROOT/.dev"
RUN="$DEV/run"
LOGS="$DEV/logs"
PORT="${GNC_DEV_PORT:-8080}"
PG_PORT="${GNC_PG_PORT:-5433}"
VM_VERSION="${GNC_VM_VERSION:-v1.158.0}"
VM_ADDR="127.0.0.1:8428"
DB_NAME="gncnms_dev"
DB_URL="postgres://postgres@127.0.0.1:$PG_PORT/$DB_NAME?sslmode=disable"
ADMIN_EMAIL="${GNC_ADMIN_EMAIL:-admin@gnc.local}"
ADMIN_PASSWORD="${GNC_ADMIN_PASSWORD:-gnc-admin-123}"
# One loopback address per simulated vendor: devices are unique per
# (tenant, IP), so the five simulators cannot share 127.0.0.1.
SIM_IPS=(127.0.0.11 127.0.0.12 127.0.0.13 127.0.0.14 127.0.0.15)
mkdir -p "$DEV/bin" "$RUN" "$LOGS"

alive() { [ -f "$RUN/$1.pid" ] && kill -0 "$(cat "$RUN/$1.pid")" 2>/dev/null; }

stop() {
  for svc in gncnms fakeros snmpsim vm; do
    if alive "$svc"; then
      kill "$(cat "$RUN/$svc.pid")" && echo "stopped $svc"
    fi
    rm -f "$RUN/$svc.pid"
  done
}

status() {
  for svc in vm snmpsim fakeros gncnms; do
    if alive "$svc"; then echo "$svc: running (pid $(cat "$RUN/$svc.pid"))"; else echo "$svc: stopped"; fi
  done
  /usr/lib/postgresql/16/bin/pg_isready -h 127.0.0.1 -p "$PG_PORT" || true
}

case "${1:-start}" in
  stop) stop; exit 0 ;;
  status) status; exit 0 ;;
  start) ;;
  *) echo "usage: $0 [start|stop|status]" >&2; exit 2 ;;
esac

echo "== PostgreSQL"
bash "$ROOT/scripts/dev-db.sh"
PSQL=(psql -h 127.0.0.1 -p "$PG_PORT" -U postgres -qtA)
if [ "$("${PSQL[@]}" -c "SELECT 1 FROM pg_database WHERE datname='$DB_NAME'")" != "1" ]; then
  "${PSQL[@]}" -c "CREATE DATABASE $DB_NAME"
fi

echo "== VictoriaMetrics $VM_VERSION"
if [ ! -x "$DEV/bin/victoria-metrics-prod" ]; then
  url="https://github.com/VictoriaMetrics/VictoriaMetrics/releases/download/$VM_VERSION/victoria-metrics-linux-amd64-$VM_VERSION.tar.gz"
  curl -fsSL "$url" | tar -xz -C "$DEV/bin" victoria-metrics-prod
fi
if ! alive vm; then
  nohup "$DEV/bin/victoria-metrics-prod" -storageDataPath="$DEV/vm" -retentionPeriod=13M \
    -httpListenAddr="$VM_ADDR" >"$LOGS/vm.log" 2>&1 &
  echo $! >"$RUN/vm.pid"
fi

echo "== snmpsim (${SIM_IPS[*]} port 1161)"
SNMPSIM="$DEV/venv/bin/snmpsim-command-responder"
if [ ! -x "$SNMPSIM" ]; then
  python3 -m venv "$DEV/venv"
  "$DEV/venv/bin/pip" install -q snmpsim-lextudio
fi
if ! alive snmpsim; then
  cache="$DEV/snmpsim-cache"
  mkdir -p "$cache" && chmod 0777 "$cache"
  args=(--data-dir="$ROOT/testdata/snmprec" --cache-dir="$cache" --log-level=error)
  for ip in "${SIM_IPS[@]}"; do args+=(--agent-udpv4-endpoint="$ip:1161"); done
  # snmpsim refuses to run as root; it drops to nobody, which needs a
  # readable data dir and a writable cache.
  if [ "$(id -u)" = "0" ]; then
    args+=(--process-user=nobody --process-group=nogroup)
    chmod -R o+rX "$ROOT/testdata"
  fi
  nohup "$SNMPSIM" "${args[@]}" >"$LOGS/snmpsim.log" 2>&1 &
  echo $! >"$RUN/snmpsim.pid"
fi

echo "== Router tiruan (127.0.0.12:8729)"
if [ "${GNC_DEV_REBUILD:-0}" = "1" ] || [ ! -x "$DEV/bin/fakerouteros" ] || [ -n "$(find "$ROOT/cmd" "$ROOT/internal" -newer "$DEV/bin/fakerouteros" -print -quit)" ]; then
  (cd "$ROOT" && go build -o "$DEV/bin/fakerouteros" ./cmd/fakerouteros)
fi
if ! alive fakeros; then
  nohup "$DEV/bin/fakerouteros" -cert "$DEV/fakeros.crt" -key "$DEV/fakeros.key" >"$LOGS/fakeros.log" 2>&1 &
  echo $! >"$RUN/fakeros.pid"
fi

echo "== GNC NMS"
if [ "${GNC_DEV_REBUILD:-0}" = "1" ] || [ ! -f "$ROOT/web/dist/index.html" ]; then
  (cd "$ROOT/web" && npm ci --no-audit --no-fund --loglevel=error && npm run build)
fi
if [ "${GNC_DEV_REBUILD:-0}" = "1" ] || [ ! -x "$DEV/bin/gncnms" ] || [ -n "$(find "$ROOT/cmd" "$ROOT/internal" "$ROOT/web/dist" -newer "$DEV/bin/gncnms" -print -quit)" ]; then
  (cd "$ROOT" && go build -o "$DEV/bin/gncnms" ./cmd/gncnms)
fi
[ -f "$DEV/secret.key" ] || head -c 32 /dev/urandom | base64 >"$DEV/secret.key"
export GNC_DATABASE_URL="$DB_URL" GNC_SECRET_KEY="$(cat "$DEV/secret.key")" GNC_VM_URL="http://$VM_ADDR" \
  GNC_LISTEN="127.0.0.1:$PORT" GNC_ADMIN_EMAIL="$ADMIN_EMAIL" GNC_ADMIN_PASSWORD="$ADMIN_PASSWORD" \
  GNC_POLL_INTERVAL="${GNC_POLL_INTERVAL:-30s}"
"$DEV/bin/gncnms" migrate
if ! alive gncnms; then
  nohup "$DEV/bin/gncnms" server >"$LOGS/gncnms.log" 2>&1 &
  echo $! >"$RUN/gncnms.pid"
fi
for _ in $(seq 1 50); do
  code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/api/v1/me" || true)
  [ "$code" = "401" ] && break
  sleep 0.2
done
[ "$code" = "401" ] || { echo "server did not start; see $LOGS/gncnms.log" >&2; exit 1; }

echo "== Demo data"
python3 "$ROOT/scripts/dev-seed.py" "http://127.0.0.1:$PORT" "$ADMIN_EMAIL" "$ADMIN_PASSWORD" "${SIM_IPS[@]}"
# A simulated device carries its address as name until its first poll, and the
# history is keyed by name.
for _ in $(seq 1 90); do
  [ "$("${PSQL[@]}" -d "$DB_NAME" -c "SELECT count(*) FROM devices WHERE ip::text LIKE '127.0.0.%' AND hostname=ip::text")" = "0" ] && break
  sleep 1
done
"${PSQL[@]}" -d "$DB_NAME" -f "$ROOT/scripts/dev-history.sql"
# Rising metrics for the capacity forecast, older than what the live polls wrote.
python3 -I "$ROOT/scripts/dev-metrics.py" "http://127.0.0.1:$PORT" "$ADMIN_EMAIL" "$ADMIN_PASSWORD" "http://$VM_ADDR"

cat <<MSG

GNC NMS berjalan di http://127.0.0.1:$PORT
  Admin platform : $ADMIN_EMAIL / $ADMIN_PASSWORD
  NOC GNC        : noc@gnc.local / gnc-noc-123
  Pemantau demo  : viewer@demo.local / gnc-viewer-123
Router tiruan (RouterOS API): 127.0.0.12:8729
Log ada di $LOGS. Hentikan dengan: scripts/dev-stack.sh stop
MSG
