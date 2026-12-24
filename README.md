# GNC NMS

Sistem pemantauan jaringan multi-pelanggan untuk GNC. Satu instalasi melayani
banyak pelanggan GNC: tiap pelanggan hanya melihat perangkatnya sendiri,
sedangkan tim NOC GNC melihat semua pelanggan yang dipegangnya.

GNC NMS terinspirasi dari fitur LibreNMS, tetapi dibangun ulang dari nol
(Go, PostgreSQL, VictoriaMetrics, React) untuk memperbaiki kelemahan yang
banyak dikeluhkan pengguna LibreNMS. Tidak ada kode LibreNMS yang disalin;
yang dipakai hanya fakta OID vendor.

| Keluhan umum pada LibreNMS | Di GNC NMS |
|---|---|
| Polling 5 menit dengan poller PHP yang sering terlambat, grafik bolong | Poller Go konkuren, interval 60 detik, durasi dan keterlambatan polling dicatat |
| Data di RRD, makin lama makin kasar; grafik bagus perlu Grafana | VictoriaMetrics (retensi 13 bulan) dan grafik interaktif bawaan |
| Rule alert berbasis SQL | Rule terstruktur: pilih kondisi, batas, durasi, tingkat |
| Alert palsu saat reboot dan flapping | Konfirmasi 3 siklus sebelum DOWN, deteksi reboot via sysUpTime, deteksi flapping, dependensi induk-anak |
| Multi-tenant terbatas | Pelanggan (tenant) adalah konsep inti; akses lintas pelanggan selalu 404 |
| Tidak ada WhatsApp | Telegram, WhatsApp (Meta Cloud API atau gateway HTTP), e-mail, webhook |
| Banyak halaman perlu di-refresh | Pembaruan langsung lewat Server-Sent Events |

## Fitur versi ini

- Login dengan empat peran (lihat [Peran](#peran)) dan isolasi data per pelanggan.
- Tambah perangkat satu per satu atau pindai subnet (CIDR, maksimal /20).
- Polling ICMP (latensi, packet loss) dan SNMP v1/v2c/v3 setiap 60 detik.
- Deteksi vendor otomatis: Cisco (IOS, IOS-XE, NX-OS), MikroTik RouterOS,
  Ruijie, FortiGate, Aruba; perangkat lain lewat SNMP generik.
- Metrik: uptime, status dan trafik interface (counter 64-bit, cadangan 32-bit),
  error, CPU, memori, suhu, tegangan, sesi FortiGate.
- Grafik per perangkat dan per port dengan preset 1 jam sampai 30 hari,
  seret untuk memperbesar, waktu dalam WIB.
- Trafik port real-time: diperbarui tiap 2 detik, 5 menit terakhir (lihat
  [Trafik real-time](#trafik-real-time)).
- Poller SNMP buatan sendiri (tim GNC): ambil nilai tunggal atau tabel dari
  OID apa pun, dengan rumus, daftar nilai enum, uji langsung di perangkat,
  SNMP walk, dan MIB yang bisa diunggah. Hasilnya tampil sebagai grafik dan
  tab Tabel di halaman perangkat (riwayat 30 hari) dan bisa dipakai di aturan
  alert "Nilai poller".
- Paket poller bawaan yang langsung jalan tanpa disusun: MikroTik (lease DHCP,
  pengguna hotspot, klien wireless dan CAPsMAN, optik SFP, PoE, LTE, IPsec,
  simple queue), FortiGate (HA, VPN, VDOM, DHCP), Cisco (suhu, kipas, PSU,
  stack), Ruijie (optik SFP, kipas, PSU, suhu), Aruba Instant (AP, radio,
  SSID) dan PoE standar. Poller hanya tampil di perangkat yang benar-benar
  mengirim datanya, dan tiap paket membawa aturan alert siap pakai yang
  tinggal dinyalakan pelanggan di halaman Aturan alert.
- Tetangga dan topologi fisik dari LLDP, CDP dan neighbor MikroTik: tab
  Tetangga per perangkat dan link di peta dengan nama port, status dan
  utilisasi (lihat [Tetangga dan topologi](#tetangga-dan-topologi)).
- Alert dengan anti-alert-palsu dan notifikasi Telegram, WhatsApp, e-mail, webhook.
- Laporan ketersediaan (SLA) bulanan per pelanggan dan per perangkat, dengan
  ekspor CSV (lihat [Ketersediaan dan SLA](#ketersediaan-dan-sla)).
- Prediksi kapasitas pool DHCP, port dan memori dari tren 30 hari (lihat
  [Prediksi kapasitas](#prediksi-kapasitas)).
- Antarmuka berbahasa Indonesia (bisa diganti ke Inggris per pengguna).
- Log audit untuk setiap perubahan konfigurasi.

## Pasang dengan satu perintah

Di server Ubuntu 22.04/24.04 atau Debian 12 (RAM minimal 2 GB), sebagai root:

```bash
curl -fsSL https://raw.githubusercontent.com/ferdiptgnc/gnc-nms/main/install.sh | sudo bash
```

Skrip `install.sh` memasang Docker Engine dari repositori resmi Docker bila belum
ada, mengunduh kode ke `/opt/gnc-nms`, membuat `deploy/.env` dengan kata sandi
database, `GNC_SECRET_KEY` dan kata sandi admin acak, lalu menjalankan GNC NMS,
PostgreSQL dan VictoriaMetrics lewat Docker Compose. Di akhir, skrip menampilkan
alamat web serta e-mail dan kata sandi admin pertama. Cadangkan `deploy/.env`:
`GNC_SECRET_KEY` di dalamnya tidak bisa dibuat ulang.

Jalankan perintah yang sama untuk memperbarui ke versi terbaru; `deploy/.env`
tidak pernah ditimpa. Pengaturan opsional lewat variabel lingkungan:
`GNC_ADMIN_EMAIL` (bawaan `admin@gnc.local`) dan `GNC_HTTP_PORT` (bawaan `8080`)
untuk pemasangan pertama, `GNC_DIR` (folder pemasangan) dan `GNC_BRANCH`.
Contoh: `curl -fsSL .../install.sh | sudo GNC_ADMIN_EMAIL=noc@gnc.co.id bash`.
Dari folder kode yang sudah ada: `sudo ./install.sh` (memakai kode di folder itu
apa adanya, tanpa mengambil versi baru).

### Perintah `gncnms` di server

`install.sh` juga memasang perintah `gncnms` (dari `deploy/gncnms-cli.sh`) di
`/usr/local/bin`. Ketik `gncnms` saja untuk menu bernomor, atau langsung:

| Perintah | Fungsi |
|---|---|
| `gncnms update` | cadangkan, ambil versi terbaru, bangun ulang, tunggu sampai web menjawab |
| `gncnms update --force` | bangun ulang walau sudah versi terbaru |
| `gncnms status` | versi, kondisi web dan container |
| `gncnms logs [baris]` | ikuti log aplikasi |
| `gncnms backup` | cadangkan `deploy/.env` dan database ke `/var/backups/gnc-nms` |
| `gncnms restart`, `start`, `stop` | jalankan ulang, jalankan, atau hentikan layanan |
| `gncnms info` | alamat web, admin awal dan lokasi file |

Setiap cadangan berada di foldernya sendiri (`env`, `database.sql.gz`, `version`);
10 cadangan terbaru disimpan. Folder pemasangan dicatat di `/etc/gnc-nms.conf`
(`GNC_APP_DIR`); tambahkan `GNC_BACKUP_DIR=/path` di file itu untuk memindahkan
cadangan.

Server yang dipasang sebelum perintah ini ada mendapatkannya setelah menjalankan
perintah `curl ... | sudo bash` di atas sekali lagi.

## Mulai cepat dengan Docker Compose

Butuh Docker dengan Compose v2.

```bash
cp deploy/.env.example deploy/.env
```

Isi `deploy/.env`: `GNC_DB_PASSWORD` (huruf dan angka saja, misalnya dari
`openssl rand -hex 16`), `GNC_SECRET_KEY` (dari `openssl rand -base64 32`),
serta e-mail dan kata sandi admin pertama. Simpan `GNC_SECRET_KEY` baik-baik:
tanpa kunci ini, community SNMP dan token notifikasi yang tersimpan tidak bisa
dibaca lagi.

```bash
docker compose -f deploy/docker-compose.yml up -d --build
```

Buka `http://<server>:8080` lalu masuk dengan akun admin dari `deploy/.env`.
Langkah berikutnya: buat pelanggan, tambahkan kredensial SNMP, lalu tambahkan
perangkat atau pindai subnet.

Untuk produksi, pasang reverse proxy HTTPS (misalnya Caddy atau Nginx) di depan
port 8080. Cookie sesi otomatis bertanda `Secure` bila permintaan datang lewat
HTTPS (`X-Forwarded-Proto: https`).

## Lingkungan pengembangan

Butuh Go 1.26, Node.js 22, Python 3 dan PostgreSQL 16 (`/usr/lib/postgresql/16/bin`).

```bash
make dev
```

Perintah ini menjalankan PostgreSQL lokal, mengunduh VictoriaMetrics, menjalankan
simulator SNMP (snmpsim) untuk lima vendor di `127.0.0.11` sampai `127.0.0.15`
port 1161 dan router tiruan RouterOS API di `127.0.0.12:8729` (sumber lease DHCP
dan pool demo, serta neighbor MikroTik), lalu menjalankan GNC NMS di `http://127.0.0.1:8080` dengan data demo:

| Akun | Kata sandi | Peran |
|---|---|---|
| `admin@gnc.local` | `gnc-admin-123` | Admin platform |
| `noc@gnc.local` | `gnc-noc-123` | NOC GNC (dua pelanggan demo) |
| `viewer@demo.local` | `gnc-viewer-123` | Pemantau PT Demo Nusantara |
| `viewer@contoh.local` | `gnc-viewer-123` | Pemantau CV Contoh Jaya |

Pelanggan "CV Contoh Jaya" berisi satu perangkat yang sengaja tidak bisa
dijangkau, sehingga alert DOWN muncul setelah tiga siklus polling.

Data demo juga mengisi lokasi dan perangkat induk: `cisco-core-01` menjadi
induk `mikrotik-edge-01`, `ruijie-dist-01`, `fortigate-hq-01` dan router CV
Contoh Jaya (induk lintas pelanggan, hanya bisa dipasang admin platform), dan
`fortigate-hq-01` menjadi induk `aruba-ap-lobby`. Pemantau CV Contoh Jaya hanya
melihat "Jaringan GNC" di tempat induk itu.

Simulator juga membawa data tetangga. Kabelnya: `cisco-core-01` Te1/1/1 ↔
`mikrotik-edge-01` sfp-sfpplus1, Gi1/0/1 ↔ `ruijie-dist-01` GigabitEthernet 0/1
(LLDP dan CDP), Gi1/0/2 ↔ `fortigate-hq-01` port1, dan `fortigate-hq-01` port2 ↔
`aruba-ap-lobby` bond0. `mikrotik-edge-01` ether2 tersambung ke "ap-gudang-02"
(10.20.0.50) yang sengaja belum dipantau. Berkas `testdata/snmprec/` dibuat oleh
`scripts/gen-snmprec.py` (`python3 scripts/gen-snmprec.py testdata/snmprec`);
jangan diubah langsung. Baris untuk paket poller ada di `scripts/snmprec-extra/`.

```bash
make stop     # hentikan stack
make test     # unit test + integrasi (PostgreSQL dan snmpsim) + tes web
make smoke    # smoke test Playwright terhadap stack yang berjalan
make build    # bangun UI dan binary ./gncnms
```

Data demo juga berisi riwayat ketersediaan 30 hari dengan beberapa gangguan
(`scripts/dev-history.sql`, hanya untuk pengembangan), dan metrik naik 30 hari
untuk [Prediksi kapasitas](#prediksi-kapasitas) (`scripts/dev-metrics.py`, juga
hanya untuk pengembangan).

Semua data pengembangan ada di `.dev/` (tidak masuk git).

### Tangkapan layar

`make smoke` menyimpan tangkapan layar ke `.dev/screens/`. Tiap halaman diambil
pada 1920×1080 dan 1366×768 dengan nama `page-<nama>-<ukuran>.png`:

| Berkas (`.dev/screens/`) | Halaman |
|---|---|
| `page-ringkasan-*.png` | Ringkasan (`/`) |
| `page-devices-*.png` | Perangkat (`/devices`) |
| `page-devices-new-*.png` | Tambah perangkat (`/devices/new`) |
| `page-device-cisco-*.png` | Detail perangkat `cisco-core-01` |
| `page-map-[0-9]*.png` | Peta jaringan (`/map`) |
| `page-map-util-*.png` | Peta jaringan tampilan Utilisasi |
| `page-alerts-*.png` | Alert (`/alerts`) |
| `page-clients-*.png` | Cari klien (`/clients`) |
| `page-rules-*.png` | Aturan alert (`/rules`) |
| `page-channels-*.png` | Kanal notifikasi (`/channels`) |
| `page-credentials-*.png` | Kredensial (`/credentials`) |
| `page-tenants-*.png` | Pelanggan (`/tenants`) |
| `page-pollers-*.png` | Poller SNMP (`/pollers`) |
| `page-users-*.png` | Pengguna (`/users`) |
| `page-profile-*.png` | Profil (`/profile`) |
| `page-noc-*.png` | Layar NOC (`/noc`) |
| `page-reports-*.png` | Laporan ketersediaan semua pelanggan (`/reports`) |
| `page-report-demo-*.png` | Laporan PT Demo Nusantara |
| `page-capacity-*.png` | Laporan kapasitas (`/reports?tab=capacity`) |
| `page-noc-3-*.png` | Layar NOC ketersediaan (`/noc?layar=3`) |

Berkas lain di folder itu merekam langkah smoke test, termasuk tampilan
pemantau pelanggan (`13-viewer-map-external.png`, `13c-viewer-noc-map.png`) dan
tab Tetangga `cisco-core-01` (`10b-neighbors.png`).

## Ketersediaan dan SLA

Halaman Laporan (`/reports`) menghitung ketersediaan per bulan; Ringkasan dan
layar NOC menampilkan bulan berjalan.

- **Yang dihitung:** waktu up dibagi waktu yang dipantau (up, down dan tak
  terjangkau). Angka perangkat memakai waktunya sendiri; angka pelanggan adalah
  jumlah waktu up semua perangkatnya dibagi jumlah waktu pantaunya. Status
  peringatan dihitung up. Tak terjangkau dihitung tidak tersedia, tetapi
  ditulis terpisah dari down.
- **Lama gangguan** pelanggan adalah gabungan waktu ketika setidaknya satu
  perangkat down atau tak terjangkau, bukan jumlah jam semua perangkat.
- **Yang tidak dihitung:** waktu GNC NMS sendiri tidak memantau, yaitu jeda
  lebih dari `max(3 menit, 3 × GNC_POLL_INTERVAL)`. Gangguan jaringan di sisi
  GNC NMS tetap dihitung. Waktu ketika perangkat dinonaktifkan juga tidak
  dihitung, karena menonaktifkan menutup periode berjalannya.
- **Warna hari:** hijau tanpa gangguan, kuning ada gangguan tetapi hari itu
  masih sesuai target, merah di bawah target, kosong tidak ada data.
- **Target** bawaan 99,5% per pelanggan (90 sampai 100), diubah di halaman
  Pelanggan oleh admin platform atau NOC.
- **Zona waktu:** `GNC_TIMEZONE` (bawaan `Asia/Jakarta`) menentukan batas hari
  dan bulan.
- **Riwayat** disimpan 24 bulan. Perangkat yang dihapus tetap ada di laporan.
- **Saat pertama kali dijalankan** pada instalasi lama, riwayat dibangun dari log
  kejadian, bukan dari hasil polling. Selang flapping tidak tercatat di log itu,
  jadi tidak dihitung (bukan dianggap up). Bulan yang datanya tidak penuh
  ditandai "Data mulai {tanggal}".

Tombol "Unduh CSV" (`/api/v1/availability.csv?month=2026-12&tenant=1`, tanpa
`tenant` berarti semua pelanggan yang boleh dilihat) menghasilkan satu baris per
perangkat per hari yang dipantau:

```
tanggal,pelanggan,perangkat,menit_up,menit_down,menit_tak_terjangkau,persen
```

Kolom menit berdesimal dua angka dan `persen` tiga angka, dengan titik sebagai
pemisah desimal.

## Prediksi kapasitas

GNC NMS memperkirakan kapan kapasitas akan habis dari tren 30 hari (29 hari
penuh dan hari ini, satu nilai tertinggi per hari, batas hari menurut
`GNC_TIMEZONE`). Hasilnya tampil di panel "Prediksi kapasitas" pada Ringkasan
dan di Laporan > Kapasitas (`/reports?tab=capacity`).

| Yang diperkirakan | Nilai harian | Ambang |
|---|---|---|
| Pool DHCP | Persen alamat terpakai | 100% (penuh) |
| Port | Trafik puncak (arah yang lebih sibuk) terhadap kecepatan port saat ini | Ambang aturan "pemakaian port tinggi" yang berlaku untuk port itu, atau 80% |
| Memori | Persen memori terpakai | Ambang aturan "memori tinggi" yang berlaku, atau 90% |

Sebuah item baru tampil bila semua syarat ini terpenuhi:

- ada sedikitnya 7 titik harian;
- trennya naik dan cukup konsisten (R² minimal 0,3);
- nilai sekarang dan garis tren hari ini masih di bawah ambang;
- ambang diperkirakan tercapai paling lama 90 hari lagi;
- masih naik di ujung: tren 10 hari terakhir (minimal 5 titik) setidaknya
  seperempat tren 30 hari, sehingga lonjakan sekali yang sudah mendatar sekitar
  10 hari atau lebih tidak dianggap tren;
- ada data dalam 3 hari terakhir atau hari ini (pool yang dihapus atau perangkat
  yang tidak terjangkau berhenti diperkirakan).

Nilai port di atas 105% dari kecepatannya (lonjakan counter) dianggap tidak ada
data. Port yang down, port yang kecepatannya tidak diketahui atau nol, dan
perangkat yang dinonaktifkan tidak pernah diperkirakan. Pool selalu memakai 100%,
apa pun ambang aturan alert pool DHCP pelanggan.

Hari ini baru ikut dihitung setelah nilainya menyamai atau melewati puncak hari
lengkap terakhir, supaya hari yang belum selesai tidak membuat tren terlihat
turun. Perhitungan berjalan 2 menit setelah server mulai, lalu setiap
`GNC_FORECAST_INTERVAL` (bawaan `1h`, minimal `15m`). Admin platform bisa
menekan "Hitung ulang" di Laporan > Kapasitas untuk menjalankannya saat itu juga.

Kedua tampilan menuliskan "dihitung <jam>", yaitu waktu perhitungan berhasil
paling lama di antara pelanggan yang ditampilkan. Bila umurnya lebih dari 3 ×
`GNC_FORECAST_INTERVAL`, atau perhitungan sesudahnya gagal, muncul peringatan
"Prediksi belum diperbarui sejak <waktu>" dan baris lama tetap ditampilkan. Bila
ada pelanggan yang belum pernah dihitung, tertulis "Prediksi belum dihitung."

**Data demo.** `scripts/dev-metrics.py` menulis sekali riwayat buatan yang naik:
`pool-tamu` dari 60% ke 90%, puncak harian `sfp-sfpplus1` dari 40% ke 66%
kecepatannya, dan memori `cisco-core-01` yang naik pelan sampai bacaan
simulatornya. Sampel buatan selalu lebih tua daripada sampel hasil polling,
sehingga setelah itu trennya mengikuti nilai simulator yang datar: item port bisa
hilang dalam 1–2 hari dan item memori dalam sekitar seminggu (item pool bertahan
beberapa minggu). Bila riwayat demo berumur 12 jam atau lebih, `make smoke` hanya
memeriksa item pool. Untuk demo yang segar, hentikan stack, hapus `.dev/vm`, lalu
jalankan lagi.

## Tetangga dan topologi

GNC NMS mencari tahu perangkat mana tersambung ke port mana, lalu menampilkannya
di tab **Tetangga** halaman perangkat dan sebagai link fisik di Peta jaringan.

| Sumber | Dibaca dari |
|---|---|
| LLDP (semua vendor) | LLDP-MIB lewat SNMP |
| CDP (Cisco) | CISCO-CDP-MIB lewat SNMP |
| MikroTik | RouterOS API `/ip/neighbor` bila perangkat punya kredensial RouterOS API (menggantikan hasil LLDP dari SNMP), selain itu `mtxrNeighborTable` (MIKROTIK-MIB) lewat SNMP, ditampilkan sebagai MNDP |

Perangkatnya sendiri harus menjalankan protokol tersebut di port yang dipakai.
Di MikroTik, aktifkan dengan:

```routeros
/ip neighbor discovery-settings set protocol=cdp,lldp,mndp
```

**Jadwal.** Pengambilan pertama 1 menit setelah server mulai, lalu setiap
`GNC_TOPOLOGY_INTERVAL` (bawaan `30m`, minimal `5m`). "Polling sekarang" di
halaman perangkat juga mengambil ulang tetangga perangkat itu di latar belakang.
Perangkat yang dinonaktifkan, down atau tak terjangkau dilewati.

**Pencocokan.** Tetangga dicocokkan ke perangkat yang dipantau lewat IP
manajemen, lalu MAC chassis atau port, lalu sysName tanpa nama domain. Kunci
yang dimiliki lebih dari satu perangkat tidak dipakai. IP dan nama dicari dulu
di perangkat pelanggan yang sama dengan pelapor; nama tidak pernah dicocokkan
lintas pelanggan, dan IP hanya bila pelanggan itu sendiri tidak memakai IP
tersebut dan MAC chassis-nya tidak bertentangan.

**Tetangga yang hilang.** Tetangga yang tidak terlihat lagi pada pengambilan
berhasil ditandai "Hilang sejak {waktu}" (di peta: garis putus abu-abu), dan
dihapus setelah 7 hari. Pengambilan yang gagal tidak mengubah data lama.

**Pantau.** Tetangga yang belum ada di GNC NMS bertanda "Belum dipantau". Admin
platform dan admin pelanggan mendapat tombol "Pantau", yang membuka form Tambah
perangkat berisi IP, nama, pelanggan dan perangkat induknya. Pilih kredensial
SNMP lalu simpan; setelah polling pertama, tekan "Polling sekarang" di perangkat
yang melaporkannya agar link langsung tersambung (atau tunggu jadwal
berikutnya). Di peta, tetangga ini baru tampil setelah "Tampilkan tetangga yang
belum dipantau" dicentang.

**Lintas pelanggan.** Bila tetangga adalah perangkat di luar akses pengguna,
yang tampil hanya apa yang dilaporkan perangkatnya sendiri (nama, port, IP),
tanpa status, tautan atau tombol "Pantau"; di peta ia menjadi "Jaringan GNC".

## Trafik real-time

Tombol **Real-time** di kartu Trafik (tab Ringkasan dan tab Port) mengganti
grafik riwayat dengan trafik port yang dibaca langsung dari perangkat tiap
2 detik. Grafiknya menampilkan 5 menit terakhir, dengan nilai Masuk dan Keluar
saat ini di atasnya. Klik tombol yang sama untuk kembali ke grafik riwayat.

- Semua pengguna yang bisa melihat perangkat boleh memakainya, termasuk
  pelanggan untuk perangkatnya sendiri.
- Pembacaan berhenti sendiri saat tab browser tidak terlihat (lanjut lagi
  saat terlihat) dan setelah 10 menit (klik **Lanjutkan** untuk 10 menit lagi),
  supaya halaman yang terlupa tidak terus membaca perangkat.
- Beban ke perangkat dibatasi di server: satu port dibaca paling sering sekali
  per detik (penonton lain memakai hasil yang sama), paling banyak 4 port per
  perangkat dipantau bersamaan, dan perangkat yang tidak menjawab dalam 2 detik
  dilewati sampai pembacaan berikutnya.
- Satu pembacaan adalah satu SNMP GET berisi counter 64-bit (ifHCInOctets,
  ifHCOutOctets), counter 32-bit sebagai cadangan, dan ifOperStatus. Counter
  32-bit yang berputar dihitung benar; counter yang ter-reset (perangkat
  reboot) tidak digambar sebagai lonjakan.
- Data real-time tidak disimpan. Riwayat tetap dari polling biasa
  (`GNC_POLL_INTERVAL`, bawaan 60 detik).
- Perlu kredensial SNMP di perangkat dan perangkat yang aktif.

API-nya: `GET /api/v1/devices/{id}/ports/{ifIndex}/live`, jawabannya counter
mentah (sebagai teks, karena 64-bit) dan waktu baca dalam milidetik.

## Layar NOC

`/noc` adalah tampilan gelap untuk layar dinding, tanpa menu aplikasi. Ada tiga
layar, ringkasan, peta dan ketersediaan per pelanggan, yang berganti sendiri dan
diperbarui otomatis.

| Tombol | Fungsi |
|---|---|
| Panah kiri / kanan | Layar sebelumnya / berikutnya |
| Spasi | Jeda atau lanjutkan pergantian (tidak berlaku bila layar dikunci `?layar=`) |
| F | Masuk atau keluar layar penuh |

| Parameter | Fungsi |
|---|---|
| `?layar=1`, `?layar=2` atau `?layar=3` | Kunci di satu layar |
| `?putar=0` | Matikan pergantian otomatis |
| `?pelanggan=<id>` | Tampilkan satu pelanggan saja (tim GNC; pengguna pelanggan selalu hanya melihat pelanggannya) |

Parameter bisa digabung, misalnya `/noc?layar=2&pelanggan=1`.

## Sesi login

Sesi bersifat geser: setiap permintaan yang terautentikasi memperpanjangnya
menjadi 7 hari dari sekarang (ditulis paling sering sekali per jam), termasuk
cookie di browser. Sesi yang tidak dipakai 7 hari kedaluwarsa. Layar NOC yang
dibiarkan menyala tetap masuk karena ia mengambil data secara berkala.

## Variabel lingkungan

| Variabel | Wajib | Bawaan | Keterangan |
|---|---|---|---|
| `GNC_DATABASE_URL` | ya | | URL PostgreSQL, misalnya `postgres://gnc:rahasia@db:5432/gncnms?sslmode=disable` |
| `GNC_SECRET_KEY` | ya | | 32 byte acak dalam base64; mengenkripsi community SNMP, kunci v3 dan konfigurasi kanal (AES-256-GCM) |
| `GNC_VM_URL` | | `http://127.0.0.1:8428` | Alamat VictoriaMetrics |
| `GNC_LISTEN` | | `:8080` | Alamat HTTP |
| `GNC_ADMIN_EMAIL`, `GNC_ADMIN_PASSWORD` | | | Admin platform pertama, dibuat hanya jika belum ada pengguna sama sekali |
| `GNC_POLL_INTERVAL` | | `60s` | Interval polling |
| `GNC_TIMEZONE` | | `Asia/Jakarta` | Zona waktu batas hari dan bulan laporan ketersediaan. Dengan Docker Compose, isi di `deploy/.env`. |
| `GNC_FORECAST_INTERVAL` | | `1h` | Jarak antar perhitungan [Prediksi kapasitas](#prediksi-kapasitas) (minimal 15m). Dengan Docker Compose, isi di `deploy/.env`. |
| `GNC_TOPOLOGY_INTERVAL` | | `30m` | Jarak antar pengambilan [tetangga](#tetangga-dan-topologi) (minimal 5m). Dengan Docker Compose, isi di `deploy/.env`. |
| `GNC_POLL_WORKERS` | | `64` | Jumlah worker polling paralel |
| `GNC_CUSTOM_WORKERS` | | `8` | Jumlah sesi SNMP paralel untuk poller buatan sendiri (minimal 1) |
| `GNC_POLLER_MAX_SERIES` | | `2000` | Batas seri metrik poller buatan sendiri per perangkat; baris tabel di atas batas tidak digrafikkan dan ditandai "dibatasi" (minimal 100) |
| `GNC_CLIENT_RETENTION` | | `720h` | Lama riwayat klien disimpan sejak terakhir terlihat; dihapus tiap hari (minimal 1h) |
| `GNC_NOTIFY_ALLOW_NETS` | | kosong | CIDR/alamat internal yang tetap boleh dihubungi kanal notifikasi (mis. gateway WhatsApp di LAN). Tanpa ini, webhook/WhatsApp/Telegram/e-mail ke alamat privat, loopback, link-local, dan CGNAT ditolak agar pelanggan tidak bisa menembak layanan internal server. Jika server memakai proxy HTTP privat, masukkan juga alamat proxy-nya. |

Migrasi database berjalan otomatis saat server mulai; bisa juga dijalankan
terpisah dengan `gncnms migrate`.

## RouterOS API (klien DHCP dan tetangga)

Daftar lease DHCP dan pemakaian pool dibaca dari router MikroTik lewat RouterOS
API, tiap 5 menit, hanya untuk perangkat yang diberi kredensial RouterOS API.
Daftar tetangganya dibaca lewat jalur yang sama setiap `GNC_TOPOLOGY_INTERVAL`
(lihat [Tetangga dan topologi](#tetangga-dan-topologi)). GNC NMS hanya
menjalankan empat perintah baca, masing-masing hanya meminta properti yang
dipakai (kalimat RouterOS API):

```
/ip/dhcp-server/lease/print =.proplist=active-address,address,active-mac-address,mac-address,host-name,comment,status,server,expires-after
/ip/pool/print =.proplist=name,ranges
/ip/pool/used/print =.proplist=pool
/ip/neighbor/print =.proplist=interface,address,mac-address,identity,platform,interface-name,discovered-by
```

Tab Klien di halaman perangkat menampilkan pemakaian tiap pool ("10 dari 11
alamat", 90.9%) di atas tabel klien; batangnya menjadi kuning mulai 90%.

Batas balasan router: satu kata paling besar 64 KiB, dan balasan satu perintah
paling besar 32 MiB. Besarnya dihitung dari jumlah byte ditambah 64 byte per
kata dan 512 byte per kalimat, kira-kira memori yang dipakai pustaka RouterOS
untuk tiap kata dan kalimat, sehingga balasan berisi banyak kalimat kecil pun
tidak bisa menghabiskan memori server. Balasan yang lebih besar ditolak dengan
"Balasan router terlalu besar" dan koneksinya ditutup. 20 000 lease dengan
semua properti di atas terisi memakai sekitar 28 MiB; router dengan lebih dari
sekitar 23 000 lease, atau lebih dari sekitar 46 000 alamat pool terpakai,
melewati batas ini dan pengambilannya gagal. Dari satu pengambilan disimpan
paling banyak 20 000 klien (sisanya diabaikan dan klien yang tidak terbaca
tidak dianggap putus) dan 256 pool per perangkat.

Bila data klien tidak diperbarui lebih dari 15 menit tanpa ada pengambilan
yang gagal (misalnya kredensial dilepas, perangkat dinonaktifkan atau tak
terjangkau), tab Klien menulis "data terakhir … Belum diperbarui sejak itu."
dan baris yang masih terhubung ditandai "data lama" dengan lampu abu-abu.

Siapkan tiap router sekali:

```routeros
/certificate add name=gnc-api common-name=gnc-api days-valid=3650 key-size=2048
/certificate sign gnc-api
/ip service set api-ssl certificate=gnc-api address=<IP-server-GNC>/32 disabled=no
/user group add name=gnc-ro policy=read,api
/user add name=gnc-nms group=gnc-ro address=<IP-server-GNC>/32 password=<sandi-kuat>
```

Lalu di GNC NMS buat kredensial jenis "RouterOS API" di halaman Kredensial dan
pilih kredensial itu di form perangkat.

**Pin sertifikat.** Mode bawaan memakai TLS (port 8729). Sertifikat router
self-signed, jadi yang dipercaya adalah sidik SHA-256-nya: sidik disimpan saat
koneksi pertama berhasil (form perangkat menampilkan "Sertifikat dipin"). Bila
sertifikat router berubah, pengambilan gagal dengan "Sertifikat router berubah"
dan data klien lama tidak diubah. Jika pergantian itu disengaja (router diganti
atau sertifikat dibuat ulang), tekan "Reset pin" di form perangkat; sidik baru
disimpan pada koneksi berikutnya.

**Mode plain** (port 8728) mengirim sandi tanpa enkripsi. **Hanya untuk jalur
VPN.** Mode ini hanya dipakai bila dipilih, dan perlu `/ip service` `api` yang
aktif sebagai ganti `api-ssl`:

```routeros
/ip service set api address=<IP-server-GNC>/32 disabled=no
```

Mode plain tidak memakai sertifikat, jadi form perangkat menulis "Mode plain:
tanpa sertifikat, tanpa pin." dan tidak menampilkan "Reset pin".

Sebelum rilis, periksa di satu router v6 dan satu router v7 asli (belum bisa
diuji dari lingkungan build):

- [ ] Properti lease di `.proplist` di atas (`active-address`, `address`,
  `active-mac-address`, `mac-address`, `host-name`, `comment`, `status`,
  `server`, `expires-after`) ada di kedua versi, dan router hanya mengirim
  properti yang diminta.
- [ ] `/ip/pool/print` dan `/ip/pool/used/print` dengan `.proplist`
  mengembalikan `name`, `ranges` dan daftar terpakai per `pool`.
- [ ] Perintah penyiapan di atas jalan apa adanya, dan user grup `gnc-ro` hanya
  bisa membaca.
- [ ] Satuan `mtxrHotspotActiveUserValidTillTime` (sisa waktu hotspot
  disembunyikan sampai satuannya pasti).
- [ ] Klien wireless paket `wifi` di v7 tampil atau tidak di
  `mtxrWlRtabTable`.
- [ ] `api-ssl` menawarkan TLS 1.2.

## Peran

| Peran | Bisa melihat | Bisa mengubah |
|---|---|---|
| Admin platform | Semua pelanggan | Semua, termasuk pelanggan dan pengguna |
| NOC GNC | Pelanggan yang ditugaskan | Menangani (ack) alert, polling ulang, SNMP walk, dan poller SNMP untuk perangkat pelanggan yang ditugaskan, serta target SLA pelanggan itu; tidak mengubah konfigurasi lain |
| Admin pelanggan | Pelanggannya sendiri | Perangkat, kredensial, aturan, kanal, dan pengguna pelanggannya |
| Pemantau pelanggan | Pelanggannya sendiri | Tidak ada (hanya lihat) |

## Mengganti identitas visual

Nama produk, tanda logo dan warna ada di satu file: `web/src/theme.ts`.
Ganti nilainya lalu jalankan `make build`.

## Struktur kode

```
cmd/gncnms/          binary: perintah server dan migrate
internal/api/        REST API, SSE, penyajian UI
internal/poller/     polling ICMP/SNMP dan penjadwal
internal/neighbors/  tetangga LLDP/CDP/MikroTik dan pencocokannya
internal/topology/   graf peta jaringan
internal/custompoll/ poller SNMP buatan sendiri: definisi, rumus, penjadwal
internal/mib/        indeks MIB (bawaan dan unggahan) untuk nama OID
internal/vendor/     deteksi dan driver per vendor
internal/status/     mesin status (konfirmasi down, reboot, flapping, dependensi)
internal/alerting/   mesin alert dan aturan
internal/notify/     Telegram, WhatsApp, e-mail, webhook
internal/store/      akses PostgreSQL, selalu dibatasi per pelanggan
internal/metrics/    tulis dan query VictoriaMetrics
web/                 aplikasi React (Vite, TypeScript, uPlot)
deploy/              Dockerfile dan docker-compose.yml
docs/superpowers/    desain dan rencana implementasi
```

## Roadmap

- Paket poller controller ArubaOS dan switch AOS-CX (sasaran OS untuk paket sudah ada).
- Collector remote (binary yang sama, mode `collector`) dengan buffer saat WAN putus.
- Driver API vendor: RouterOS API (CAPsMAN, queue, PPPoE/hotspot), FortiGate
  REST (SD-WAN, VPN), Aruba (AP dan client).
- Backup konfigurasi dengan diff, NetFlow/sFlow/IPFIX, laporan SLA PDF,
  eskalasi dan jadwal piket, branding per pelanggan, deteksi anomali.

## Pertanyaan terbuka untuk GNC

- Logo, warna resmi dan nama produk (saat ini nama kerja "GNC NMS").
- Penyedia WhatsApp yang dipakai GNC (Meta Cloud API atau gateway tertentu).
- Perkiraan jumlah perangkat per pelanggan dan total, untuk sizing server.
- Lisensi produk. Sampai diputuskan, repositori ini tidak memuat file LICENSE.
