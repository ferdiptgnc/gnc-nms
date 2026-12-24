#!/usr/bin/env bash
# gncnms: day-to-day commands for a GNC NMS server installed with install.sh.
# install.sh copies this file to /usr/local/bin/gncnms and records the install
# directory in /etc/gnc-nms.conf.
#
#   gncnms            menu
#   gncnms update     back up, pull the latest code, rebuild and restart
#   gncnms help       all commands
set -euo pipefail

CONF_FILE=${GNC_CONF_FILE:-/etc/gnc-nms.conf}
BACKUP_KEEP=${GNC_BACKUP_KEEP:-10}

say() { printf '\n==> %s\n' "$*"; }
die() { printf 'GAGAL: %s\n' "$*" >&2; exit 1; }

# env_get KEY FILE prints the last value of KEY in a dotenv file (without sourcing it).
env_get() { sed -n "s/^$1=//p" "$2" | tail -n 1 | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"; }

APP_DIR=""
BACKUP_DIR=""
if [ -r "$CONF_FILE" ]; then
	APP_DIR=$(env_get GNC_APP_DIR "$CONF_FILE")
	BACKUP_DIR=$(env_get GNC_BACKUP_DIR "$CONF_FILE")
fi
APP_DIR=${GNC_APP_DIR:-${APP_DIR:-/opt/gnc-nms}}
BACKUP_DIR=${GNC_BACKUP_DIR:-${BACKUP_DIR:-/var/backups/gnc-nms}}
COMPOSE_FILE="$APP_DIR/deploy/docker-compose.yml"
ENV_FILE="$APP_DIR/deploy/.env"

need_root() { [ "$(id -u)" -eq 0 ] || die "jalankan sebagai root, misalnya: sudo gncnms $1"; }
need_install() {
	[ -f "$COMPOSE_FILE" ] || die "GNC NMS tidak ditemukan di $APP_DIR (atur GNC_APP_DIR di $CONF_FILE)"
}
compose() { docker compose -f "$COMPOSE_FILE" "$@"; }

http_port() {
	local port=""
	[ -f "$ENV_FILE" ] && port=$(env_get GNC_HTTP_PORT "$ENV_FILE")
	echo "${port:-8080}"
}

version_line() {
	git -C "$APP_DIR" log -1 --format='%h, %cd' --date=format:'%Y-%m-%d %H:%M' 2>/dev/null || echo "tidak diketahui"
}

# --- Commands -------------------------------------------------------------------------

cmd_status() {
	need_install
	local port
	port=$(http_port)
	echo "Folder  : $APP_DIR"
	echo "Versi   : $(version_line)"
	if curl -fsS -o /dev/null --max-time 5 "http://127.0.0.1:$port/"; then
		echo "Web     : menjawab di port $port"
	else
		echo "Web     : TIDAK menjawab di port $port"
	fi
	echo
	compose ps
}

cmd_backup() {
	need_root backup
	need_install
	local stamp dest
	stamp=$(date +%Y%m%d-%H%M%S)
	dest="$BACKUP_DIR/$stamp"
	mkdir -p "$dest"
	chmod 700 "$BACKUP_DIR" "$dest"
	say "Mencadangkan ke $dest"
	[ -f "$ENV_FILE" ] && install -m 600 "$ENV_FILE" "$dest/env"
	git -C "$APP_DIR" rev-parse HEAD >"$dest/version" 2>/dev/null || true
	# pg_dump writes to a temporary name first so a failed dump never looks complete.
	if ! compose exec -T postgres pg_dump -U gnc gncnms | gzip >"$dest/database.sql.gz.part"; then
		rm -f "$dest/database.sql.gz.part"
		die "pg_dump gagal; apakah layanan postgres berjalan? (gncnms status)"
	fi
	mv "$dest/database.sql.gz.part" "$dest/database.sql.gz"
	chmod 600 "$dest"/*
	echo "Selesai: pengaturan (env), database (database.sql.gz) dan versi kode."
	prune_backups
}

# prune_backups keeps the newest BACKUP_KEEP backup folders.
prune_backups() {
	local old
	[ "$BACKUP_KEEP" -gt 0 ] 2>/dev/null || return 0
	old=$(find "$BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d -name '20*' | sort -r | tail -n +"$((BACKUP_KEEP + 1))")
	[ -n "$old" ] || return 0
	echo "Menghapus cadangan lama (menyimpan $BACKUP_KEEP terbaru):"
	while IFS= read -r dir; do
		echo "  $dir"
		rm -rf -- "$dir"
	done <<<"$old"
}

cmd_update() {
	need_root update
	need_install
	[ -d "$APP_DIR/.git" ] || die "$APP_DIR bukan salinan git; pasang ulang dengan install.sh"
	local force="" branch before after
	[ "${1:-}" = "--force" ] && force=1
	branch=$(git -C "$APP_DIR" rev-parse --abbrev-ref HEAD)
	[ "$branch" != "HEAD" ] || die "$APP_DIR tidak berada di cabang mana pun; jalankan: git -C $APP_DIR checkout main"
	say "Memeriksa versi baru ($branch)"
	git -C "$APP_DIR" fetch --quiet origin "$branch"
	before=$(git -C "$APP_DIR" rev-parse HEAD)
	after=$(git -C "$APP_DIR" rev-parse "origin/$branch")
	if [ "$before" = "$after" ] && [ -z "$force" ]; then
		echo "Sudah versi terbaru: $(version_line)"
		echo "Untuk membangun ulang tetap: gncnms update --force"
		return 0
	fi
	if [ "$before" != "$after" ]; then
		echo "Perubahan baru:"
		git -C "$APP_DIR" log --oneline --no-decorate "$before..$after" | head -n 20
	fi
	cmd_backup
	say "Memperbarui kode"
	git -C "$APP_DIR" merge --quiet --ff-only "origin/$branch" ||
		die "perubahan lokal di $APP_DIR menghalangi pembaruan; lihat: git -C $APP_DIR status"
	# install.sh run from the checkout rebuilds the containers, runs migrations at
	# start-up, waits for the web port and reinstalls this command.
	bash "$APP_DIR/install.sh"
	echo
	echo "Versi sekarang: $(version_line)"
	echo "Bila ada masalah, cadangan terakhir ada di $BACKUP_DIR."
}

cmd_logs() {
	need_install
	local lines=${1:-100}
	case "$lines" in *[!0-9]* | "") die "jumlah baris harus angka, misalnya: gncnms logs 200" ;; esac
	echo "Tekan Ctrl+C untuk keluar."
	compose logs -f --tail "$lines" gncnms
}

cmd_restart() {
	need_root restart
	need_install
	say "Menjalankan ulang GNC NMS"
	compose restart gncnms
}

cmd_start() {
	need_root start
	need_install
	say "Menjalankan GNC NMS"
	compose up -d
}

cmd_stop() {
	need_root stop
	need_install
	say "Menghentikan GNC NMS (data tetap tersimpan)"
	compose stop
}

cmd_info() {
	need_install
	local ip
	ip=$(hostname -I 2>/dev/null | awk '{print $1}')
	echo "Alamat     : http://${ip:-<ip-server>}:$(http_port)"
	if [ -r "$ENV_FILE" ]; then
		echo "Admin awal : $(env_get GNC_ADMIN_EMAIL "$ENV_FILE")"
		echo "             kata sandi awal ada di GNC_ADMIN_PASSWORD dalam $ENV_FILE"
	fi
	echo "Pengaturan : $ENV_FILE"
	echo "Cadangan   : $BACKUP_DIR"
	echo "Versi      : $(version_line)"
}

cmd_help() {
	cat <<'EOF'
Pemakaian: gncnms [perintah]

  (tanpa perintah)  tampilkan menu
  update            cadangkan, ambil versi terbaru, bangun ulang dan jalankan
  update --force    bangun ulang walau sudah versi terbaru
  status            versi, kondisi web dan container
  logs [baris]      ikuti log aplikasi (bawaan 100 baris terakhir)
  backup            cadangkan pengaturan dan database ke /var/backups/gnc-nms
  restart           jalankan ulang aplikasi
  start | stop      jalankan atau hentikan semua layanan (data tetap tersimpan)
  info              alamat web, admin awal dan lokasi file
  help              bantuan ini
EOF
}

cmd_menu() {
	local choice
	while true; do
		cat <<EOF

GNC NMS  ($(version_line))

  1) Perbarui ke versi terbaru
  2) Status
  3) Lihat log
  4) Cadangkan sekarang
  5) Jalankan ulang aplikasi
  6) Info alamat dan admin
  0) Keluar
EOF
		read -r -p "Pilih [0-6]: " choice || return 0
		case "$choice" in
		1) run_menu_item cmd_update ;;
		2) run_menu_item cmd_status ;;
		3) run_menu_item cmd_logs ;;
		4) run_menu_item cmd_backup ;;
		5) run_menu_item cmd_restart ;;
		6) run_menu_item cmd_info ;;
		0 | q | Q) return 0 ;;
		*) echo "Pilihan tidak dikenal: $choice" ;;
		esac
	done
}

# run_menu_item runs one command in a subshell, so a failure or Ctrl+C (leaving the
# log view) returns to the menu instead of closing it.
run_menu_item() {
	trap ':' INT
	("$@") || echo "(perintah selesai dengan galat, lihat pesan di atas)"
	trap - INT
	read -r -p "Tekan Enter untuk kembali ke menu..." _ || true
}

main() {
	local cmd=${1:-menu}
	[ $# -gt 0 ] && shift
	case "$cmd" in
	menu) cmd_menu ;;
	update | upgrade) cmd_update "$@" ;;
	status) cmd_status ;;
	logs | log) cmd_logs "$@" ;;
	backup) cmd_backup ;;
	restart) cmd_restart ;;
	start) cmd_start ;;
	stop) cmd_stop ;;
	info) cmd_info ;;
	help | -h | --help) cmd_help ;;
	*)
		cmd_help >&2
		die "perintah tidak dikenal: $cmd"
		;;
	esac
}

# One line, so bash has read it before update replaces this file.
main "$@"; exit $?
