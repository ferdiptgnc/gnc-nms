#!/usr/bin/env bash
# GNC NMS one-command installer (Docker Compose: GNC NMS, PostgreSQL 16, VictoriaMetrics).
#
# Fresh server (Ubuntu 22.04/24.04 or Debian 12), as root:
#   curl -fsSL https://raw.githubusercontent.com/ferdiptgnc/gnc-nms/main/install.sh | sudo bash
# From a checkout:
#   sudo ./install.sh
#
# Running it again updates the code and restarts the stack. deploy/.env, which holds
# the secret key, is created once and never overwritten. It also installs the gncnms
# command (deploy/gncnms-cli.sh): after that, "gncnms update" backs up and upgrades.
#
# Optional settings (environment variables):
#   GNC_DIR          install directory when not run from a checkout (default /opt/gnc-nms)
#   GNC_REPO         git repository (default https://github.com/ferdiptgnc/gnc-nms.git)
#   GNC_BRANCH       branch (default main)
#   GNC_ADMIN_EMAIL  first platform admin (default admin@gnc.local); used on first install only
#   GNC_HTTP_PORT    web port (default 8080); used on first install only
set -euo pipefail

GNC_DIR=${GNC_DIR:-/opt/gnc-nms}
GNC_REPO=${GNC_REPO:-https://github.com/ferdiptgnc/gnc-nms.git}
GNC_BRANCH=${GNC_BRANCH:-main}
GNC_ADMIN_EMAIL=${GNC_ADMIN_EMAIL:-admin@gnc.local}
GNC_HTTP_PORT=${GNC_HTTP_PORT:-8080}

say() { printf '\n==> %s\n' "$*"; }
warn() { printf 'PERINGATAN: %s\n' "$*" >&2; }
die() { printf 'GAGAL: %s\n' "$*" >&2; exit 1; }

# env_get KEY FILE prints the last value of KEY in a dotenv file (without sourcing it).
env_get() { sed -n "s/^$1=//p" "$2" | tail -n 1 | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"; }

[ "$(id -u)" -eq 0 ] || die "jalankan sebagai root, misalnya: sudo bash install.sh"

# --- Base tools and Docker -----------------------------------------------------------

os_family() {
	[ -r /etc/os-release ] || return 0
	# shellcheck disable=SC1091
	. /etc/os-release
	case " ${ID:-} ${ID_LIKE:-} " in
	*" ubuntu "*) echo ubuntu ;;
	*" debian "*) echo debian ;;
	esac
}
FAMILY=$(os_family)

apt_install() {
	[ -n "$FAMILY" ] || die "paket '$*' belum terpasang dan OS ini bukan Ubuntu/Debian; pasang secara manual lalu jalankan lagi"
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -qq
	apt-get install -y -qq "$@" >/dev/null
}

missing=()
for tool in git curl openssl; do command -v "$tool" >/dev/null 2>&1 || missing+=("$tool"); done
if [ "${#missing[@]}" -gt 0 ]; then
	say "Memasang ${missing[*]}"
	apt_install ca-certificates "${missing[@]}"
fi

install_docker() {
	[ -n "$FAMILY" ] || die "Docker belum terpasang dan OS ini bukan Ubuntu/Debian; pasang Docker Engine dengan Compose v2 lalu jalankan lagi"
	say "Memasang Docker Engine dari repositori resmi Docker"
	# shellcheck disable=SC1091
	suite=$(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}")
	apt_install ca-certificates curl
	install -m 0755 -d /etc/apt/keyrings
	curl -fsSL "https://download.docker.com/linux/$FAMILY/gpg" -o /etc/apt/keyrings/docker.asc
	chmod a+r /etc/apt/keyrings/docker.asc
	cat >/etc/apt/sources.list.d/docker.sources <<EOF
Types: deb
URIs: https://download.docker.com/linux/$FAMILY
Suites: $suite
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF
	apt_install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
}

if ! command -v docker >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1; then
	install_docker
fi
if ! docker info >/dev/null 2>&1; then
	command -v systemctl >/dev/null 2>&1 && systemctl enable --now docker >/dev/null 2>&1 || true
	docker info >/dev/null 2>&1 || die "layanan Docker tidak berjalan; periksa 'systemctl status docker'"
fi

mem_kb=$(awk '/^MemTotal:/ {print $2}' /proc/meminfo 2>/dev/null || echo 0)
if [ "${mem_kb:-0}" -gt 0 ] && [ "$mem_kb" -lt 1900000 ]; then
	warn "RAM di bawah 2 GB; membangun aplikasi (Node.js dan Go) bisa gagal. Tambahkan swap bila perlu."
fi

# --- Code ----------------------------------------------------------------------------

script_dir=""
if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "${BASH_SOURCE[0]}" ]; then
	script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
fi

if [ -n "$script_dir" ] && [ -f "$script_dir/deploy/docker-compose.yml" ]; then
	APP_DIR=$script_dir
	say "Memakai kode di $APP_DIR"
elif [ -d "$GNC_DIR/.git" ]; then
	APP_DIR=$GNC_DIR
	say "Memperbarui kode di $APP_DIR ($GNC_BRANCH)"
	git -C "$APP_DIR" fetch --quiet origin "$GNC_BRANCH"
	git -C "$APP_DIR" checkout --quiet "$GNC_BRANCH"
	git -C "$APP_DIR" merge --quiet --ff-only "origin/$GNC_BRANCH" ||
		die "perubahan lokal di $APP_DIR menghalangi pembaruan; simpan atau buang dulu perubahan itu"
elif [ -e "$GNC_DIR" ] && [ -n "$(ls -A "$GNC_DIR" 2>/dev/null)" ]; then
	die "$GNC_DIR sudah berisi file lain; pilih folder lain dengan GNC_DIR=/path"
else
	APP_DIR=$GNC_DIR
	say "Mengunduh kode ke $APP_DIR"
	git clone --quiet --branch "$GNC_BRANCH" "$GNC_REPO" "$APP_DIR"
fi

COMPOSE_FILE="$APP_DIR/deploy/docker-compose.yml"
ENV_FILE="$APP_DIR/deploy/.env"
[ -f "$COMPOSE_FILE" ] || die "$COMPOSE_FILE tidak ditemukan"

# --- Secrets -------------------------------------------------------------------------

new_admin_password=""
if [ -f "$ENV_FILE" ]; then
	say "Memakai pengaturan yang ada di $ENV_FILE"
	for key in GNC_DB_PASSWORD GNC_SECRET_KEY GNC_ADMIN_EMAIL GNC_ADMIN_PASSWORD; do
		[ -n "$(env_get "$key" "$ENV_FILE")" ] || die "$key kosong di $ENV_FILE; isi dulu (lihat deploy/.env.example)"
	done
else
	say "Membuat $ENV_FILE dengan kunci acak"
	new_admin_password=$(openssl rand -hex 8)
	old_umask=$(umask)
	umask 077
	cat >"$ENV_FILE" <<EOF
# Dibuat oleh install.sh pada $(date -u +%Y-%m-%dT%H:%M:%SZ). Jangan dibagikan.
# Simpan salinan GNC_SECRET_KEY di tempat aman: tanpa kunci ini, community SNMP,
# kredensial RouterOS dan token notifikasi yang tersimpan tidak bisa dibaca lagi.
GNC_DB_PASSWORD=$(openssl rand -hex 16)
GNC_SECRET_KEY=$(openssl rand -base64 32)
# Admin platform pertama, hanya dibuat saat database masih kosong.
GNC_ADMIN_EMAIL=$GNC_ADMIN_EMAIL
GNC_ADMIN_PASSWORD=$new_admin_password
GNC_HTTP_PORT=$GNC_HTTP_PORT
GNC_POLL_INTERVAL=60s
# Jarak antar perhitungan prediksi kapasitas (minimal 15m).
GNC_FORECAST_INTERVAL=1h
# Jarak antar pengumpulan tetangga LLDP/CDP/MikroTik (minimal 5m).
GNC_TOPOLOGY_INTERVAL=30m
GNC_POLL_WORKERS=64
# Zona waktu batas hari dan bulan laporan ketersediaan.
GNC_TIMEZONE=Asia/Jakarta
# Jaringan internal yang boleh dihubungi kanal notifikasi, mis. 10.20.0.5,192.168.10.0/24
GNC_NOTIFY_ALLOW_NETS=
EOF
	chmod 600 "$ENV_FILE"
	umask "$old_umask"
fi

port=$(env_get GNC_HTTP_PORT "$ENV_FILE")
port=${port:-8080}

# --- Start ---------------------------------------------------------------------------

say "Membangun dan menjalankan GNC NMS (pertama kali bisa 5-10 menit)"
docker compose -f "$COMPOSE_FILE" up -d --build

say "Menunggu GNC NMS siap di port $port"
ready=""
for _ in $(seq 1 90); do
	if curl -fsS -o /dev/null "http://127.0.0.1:$port/"; then
		ready=1
		break
	fi
	sleep 2
done
if [ -z "$ready" ]; then
	docker compose -f "$COMPOSE_FILE" logs --tail 40 gncnms >&2 || true
	die "GNC NMS belum menjawab setelah 3 menit; lihat log di atas"
fi

# --- gncnms command -------------------------------------------------------------------

# The copy goes in under a temporary name and is renamed, so a running "gncnms update"
# keeps reading its own (old) file while this replaces it.
CONF_FILE=/etc/gnc-nms.conf
if [ -f "$APP_DIR/deploy/gncnms-cli.sh" ]; then
	install -m 755 "$APP_DIR/deploy/gncnms-cli.sh" /usr/local/bin/.gncnms.new
	mv -f /usr/local/bin/.gncnms.new /usr/local/bin/gncnms
	if [ ! -f "$CONF_FILE" ]; then
		printf '# Read by the gncnms command.\nGNC_APP_DIR=%s\n' "$APP_DIR" >"$CONF_FILE"
	elif [ "$(env_get GNC_APP_DIR "$CONF_FILE")" != "$APP_DIR" ]; then
		sed -i '/^GNC_APP_DIR=/d' "$CONF_FILE"
		printf 'GNC_APP_DIR=%s\n' "$APP_DIR" >>"$CONF_FILE"
	fi
fi

ip=$(hostname -I 2>/dev/null | awk '{print $1}')
cat <<EOF

GNC NMS sudah berjalan.

  Alamat   : http://${ip:-<ip-server>}:$port
EOF
if [ -n "$new_admin_password" ]; then
	cat <<EOF
  Admin    : $GNC_ADMIN_EMAIL
  Password : $new_admin_password   (ganti setelah masuk pertama kali)
EOF
else
	cat <<EOF
  Admin    : $(env_get GNC_ADMIN_EMAIL "$ENV_FILE")
  Password : kata sandi awal ada di GNC_ADMIN_PASSWORD dalam $ENV_FILE
             (berlaku sampai diganti di aplikasi)
EOF
fi
cat <<EOF
  Pengaturan: $ENV_FILE
              Cadangkan file ini; GNC_SECRET_KEY di dalamnya tidak bisa dibuat ulang.

  Menu     : gncnms          (semua perintah: gncnms help)
  Perbarui : gncnms update   (mencadangkan dulu, lalu mengambil versi terbaru)
  Log      : gncnms logs

Untuk produksi, pasang reverse proxy HTTPS (Caddy atau Nginx) di depan port $port.
EOF
if command -v ufw >/dev/null 2>&1 && grep -q '^Status: active' <<<"$(ufw status 2>/dev/null)"; then
	echo "Firewall ufw aktif: buka port dengan 'ufw allow $port/tcp' bila perlu."
fi
