# GNC NMS Tahap 2: tampilan baru dan fitur NOC lanjutan (desain)

- Tanggal: 2026-12-23
- Status: draf, menunggu persetujuan GNC
- Acuan visual: mockup di `docs/superpowers/specs/assets/2026-12-23-tahap2/`
  - `dasar-ringkasan.png`, `dasar-perangkat.png`, `dasar-tambah-perangkat.png`:
    gaya dasar yang disukai GNC ("Aku suka").
  - `advance-ringkasan.png`, `advance-detail-perangkat.png`, `advance-layar-noc.png`:
    versi advance yang dipilih GNC ("Langsung advance").
- Acuan teknis: desain MVP (`2026-12-17-gnc-nms-design.md`) dan Fase 1
  (`2026-12-20-fase1-poller-universal-design.md`). Dokumen ini menggantikan arah
  tampilan "patch panel" di `DESIGN.md`.

## 1. Maksud

GNC menilai tampilan sekarang 3 dari 10 dan "AI slop":
- setengah layar kosong;
- kerangka terasa belum jadi (bilah atas kosong, tanpa ikon, kotak "GNC NMS" seperti placeholder);
- hierarki lemah, select bawaan browser, tombol nonaktif tanpa penjelasan;
- rak perangkat memotong nama dan tidak bisa membesar;
- bilah gulir tab muncul di Windows.

Tahap 2 mengganti seluruh tampilan dengan gaya mockup yang disetujui. Sekaligus,
tahap ini menambah fitur yang membuat NOC GNC bisa bekerja dari satu layar:
- peta jaringan;
- akar masalah alert;
- ketersediaan (SLA) per pelanggan;
- prediksi kapasitas;
- panel port;
- tetangga LLDP/CDP;
- mode layar NOC untuk TV.

Ukuran berhasil: GNC memberi nilai tampilan minimal 8 dari 10. Operator NOC bisa
menjawab tiga pertanyaan dari Ringkasan tanpa pindah halaman:
1. Apa yang rusak dan apa akarnya?
2. Pelanggan mana yang terdampak?
3. Apa yang akan penuh sebentar lagi?

## 2. Tujuan, non-tujuan, anti-tujuan

**Tujuan**
- Semua halaman memakai sistem tampilan baru (bagian 6). Tidak ada halaman yang
  tertinggal dengan gaya lama.
- Fitur di bagian 9 sampai 12 berjalan dengan data nyata dari perangkat, bukan data contoh.
- Data contoh di dev stack menghasilkan tampilan yang mirip mockup, untuk demo dan pengujian visual.

**Non-tujuan** (tidak dikerjakan di tahap ini)
- Tema gelap untuk seluruh aplikasi. Hanya mode layar NOC yang gelap.
- Jendela pemeliharaan yang dikecualikan dari SLA.
- Laporan PDF dari server. Cetak memakai fitur cetak browser.
- Topologi lapis 2 dari tabel MAC/ARP. Gambar latar dan peta geografis.
- Aplikasi khusus ponsel. Di bawah 768 px tampilan tetap bisa dipakai, tetapi tidak dioptimalkan.

**Anti-tujuan** (gagal meskipun secara teknis jalan)
- Terlihat seperti template generik:
  - kartu identik di mana-mana;
  - gradien hiasan, emoji, atau label HURUF BESAR di atas setiap judul;
  - teks yang menjual, bukan menjelaskan.
- Data satu pelanggan bocor ke pelanggan lain lewat peta, pencarian, tetangga, laporan, atau layar NOC.
- Layar NOC yang perlu disentuh agar tetap berguna.
- Halaman jadi lebih lambat. Ringkasan dengan 500 perangkat harus tampil di bawah 1 detik di jaringan lokal.
- Status yang hanya dibedakan dengan warna. Setiap status juga punya label atau ikon.

## 3. Batasan

- UI berbahasa Indonesia lebih dulu; kunci terjemahan Inggris (`web/src/i18n/en.ts`) tetap dirawat.
  Kode dan komentar dalam bahasa Inggris.
- Tetap satu binary Go yang menyematkan web. Tidak ada layanan runtime baru: hanya PostgreSQL dan VictoriaMetrics.
- Dependensi baru hanya berlisensi MIT, Apache-2.0, ISC, atau OFL:
  - `@tabler/icons-react` (MIT);
  - `@fontsource/ibm-plex-sans` dan `@fontsource/ibm-plex-mono` (OFL);
  - `@dagrejs/dagre` (MIT).

  Barlow dan JetBrains Mono dihapus. Tidak memakai kit UI (MUI, Mantine, Tailwind, dan sejenisnya).
- Setiap endpoint baru memakai cakupan pelanggan (`Scope`) yang sama dengan endpoint yang ada.
- Zona waktu untuk batas hari dan bulan di laporan: `GNC_TIMEZONE`, default `Asia/Jakarta`.

## 4. Pendekatan

**Lingkup.** GNC memilih semua fitur advance sekaligus, bukan versi dasar dulu.

**Cara membangun tampilan**

| Pilihan | Untung | Rugi | Keputusan |
|---|---|---|---|
| Tulis ulang CSS dan komponen yang ada, halaman per halaman | Tetap React + CSS biasa; bebas meniru mockup persis; tanpa alat build baru | Banyak file disentuh | **Dipilih** |
| Kit UI siap pakai (MUI, Mantine, shadcn + Tailwind) | Komponen cepat tersedia | Tampilan generik, justru yang ditolak GNC; berat; melawan desain sendiri | Ditolak |
| Aplikasi web terpisah yang baru | Mulai bersih | Dua aplikasi selama transisi; kerja ganda | Ditolak |

**Data ketersediaan**

| Pilihan | Untung | Rugi | Keputusan |
|---|---|---|---|
| Tabel periode status (mulai, selesai) yang ditulis saat status terkonfirmasi berubah | Durasi tepat sampai detik; kueri per hari mudah; tidak bergantung jeda polling | Tabel baru dan isi awal dari log kejadian | **Dipilih** |
| Sampel "up=1/0" per polling di VictoriaMetrics | Sederhana | Durasi hanya perkiraan; celah saat poller mati tidak terlihat | Ditolak |
| Hitung langsung dari log kejadian setiap kali dibuka | Tanpa tabel baru | Lambat; status awal periode tidak jelas | Ditolak (dipakai hanya untuk isi awal) |

**Topologi**

| Pilihan | Untung | Rugi | Keputusan |
|---|---|---|---|
| LLDP + CDP + tetangga MikroTik lewat SNMP (atau RouterOS API bila ada), dilengkapi relasi perangkat induk | Otomatis, multi-vendor, memakai data yang sudah dipercaya perangkat | Perangkat tanpa LLDP/CDP hanya tersambung lewat relasi induk | **Dipilih** |
| Relasi perangkat induk saja | Sudah ada | Tidak otomatis; tidak tahu port dan utilisasi link | Ditolak (jadi cadangan) |
| Korelasi tabel MAC/ARP (lapis 2) | Menemukan perangkat tanpa LLDP | Berat, berisik, sering salah | Ditunda |

**Tata letak peta**

| Pilihan | Untung | Rugi | Keputusan |
|---|---|---|---|
| Otomatis berlapis (dagre) dengan kelompok per lokasi, bisa digeser dan disimpan | Rapi sejak awal; operator bisa merapikan | Satu dependensi kecil | **Dipilih** |
| Force-directed (d3-force) | Organik | Bergoyang, tidak stabil antar-muat | Ditolak |
| Manual penuh | Kendali penuh | Melelahkan untuk ratusan perangkat | Ditolak |

**Prediksi kapasitas**

| Pilihan | Untung | Rugi | Keputusan |
|---|---|---|---|
| Regresi linear di Go atas maksimum harian 30 hari dari VictoriaMetrics, dihitung tiap jam dan disimpan | Kendali atas syarat data minimum, tanggal tembus, dan kekuatan tren | Satu job latar | **Dipilih** |
| `predict_linear` MetricsQL langsung saat halaman dibuka | Tanpa tabel | Lambat untuk ribuan port; sulit memberi tanggal tembus dan menyaring tren lemah | Ditolak |

## 5. Pembagian kerja

Dikerjakan berurutan di branch `tahap2-tampilan-advance`. Tiap bagian punya
rencana sendiri dan selesai dengan semua tes hijau. Ada satu review menyeluruh di
akhir. Merge dan push ke `main` hanya setelah GNC setuju.

| Bagian | Isi | Butuh data baru? |
|---|---|---|
| 2a | Sistem tampilan, kerangka, semua halaman. Fitur dari data yang sudah ada: panel port, baris sensor, penanda grafik, akar masalah, Akui, pencarian global, lonceng, mode layar NOC. Peta jaringan dengan relasi induk. Induk lintas pelanggan oleh staf | Tidak, tetapi ada beberapa endpoint kecil dan aturan induk yang baru |
| 2b | Ketersediaan dan Laporan SLA | Ya: periode status, target SLA |
| 2c | Prediksi kapasitas | Ya: job dan tabel prediksi |
| 2d | Tetangga LLDP/CDP/MikroTik, link di peta dengan port dan utilisasi, tab Tetangga | Ya: kolektor dan tabel tetangga |

Selama 2b sampai 2d belum selesai, panel yang membutuhkannya tidak ditampilkan.
Panel itu tidak boleh tampil kosong atau berisi data palsu.

## 6. Sistem tampilan

`DESIGN.md` ditulis ulang di bagian 2a dan menjadi acuan tunggal. Nilainya:

**Warna**

| Peran | Nilai |
|---|---|
| Latar halaman | `#F3F5F8` |
| Panel | `#FFFFFF`, garis 1px `#E3E8EE`, radius 10 |
| Kontrol (input, tombol, select) | radius 8 |
| Rail navigasi | `#0B2545` (navy GNC) |
| Aksi utama | `#0B7A72` |
| Teks utama / kedua / redup | `#101828` / `#344054` / `#5E6B7D` |
| Down | `#D92D20`, teks `#B42318`, latar `#FEF3F2` |
| Peringatan | `#F79009`, teks `#B54708`, latar `#FFFAEB` |
| Up | `#17B26A`, teks `#067647` |
| Tak terjangkau | `#98A2B3`, teks `#475467` |
| Seri grafik (urutan tetap) | `#257de0`, `#f47230`, `#00b894`, `#6a4ce2`, `#ee7fac` |

Urutan seri grafik lulus validator palet. Urutan lain gagal karena jingga
bersebelahan dengan magenta. Setiap grafik memakai legenda yang memuat nilai terakhir.

**Mode layar NOC (gelap)**

| Peran | Nilai |
|---|---|
| Latar | `#07111F` |
| Panel | `#0F1E33`, garis `#1C2F4B` |
| Teks / redup | `#E6EDF7` / `#8EA3BF` |
| Status | warna status yang sama, versi terang untuk teks |
| Grafik | `#338ced` dan `#e76624` (lulus validator di latar `#0F1E33`) |

**Tipografi.** IBM Plex Sans 400/500/600/700 untuk semua teks. IBM Plex Mono hanya
untuk IP, MAC, nama interface, dan timer. Skala: 12, 13, 14 (teks), 16, 20, 24 (judul halaman), 40 (angka layar NOC).

**Ikon.** Tabler outline, stroke 1.75, ukuran 18 di rail dan 16 di tombol. Ikon selalu
disertai label, kecuali tombol ikon yang punya `aria-label` dan tooltip.

**Komponen bersama.**
- Panel dengan kepala (judul, keterangan singkat, aksi di kanan).
- Strip status bersegmen.
- Tabel dengan baris bermasalah diberi latar status.
- Kontrol segmen.
- Select dan menu kustom pengganti select bawaan.
- Tooltip, breadcrumb, badge jumlah, sparkline, dan kosong-dengan-ajakan.

Tidak ada bayangan kecuali pada menu dan tooltip yang melayang.

**Teks antarmuka.** Kalimat biasa, kata kerja jelas. Tombol menyebut hasilnya
("Tambah perangkat", "Akui"). Tombol yang nonaktif selalu disertai alasan di
dekatnya ("Pilih pelanggan dulu untuk menyimpan.").

**Responsif**

| Lebar layar | Tampilan |
|---|---|
| 1280 px ke atas | Penuh |
| 768 sampai 1279 px | Rail menyempit jadi ikon saja (seperti "Ciutkan menu") |
| Di bawah 768 px | Rail jadi laci |

Tab tidak memunculkan bilah gulir: tab yang tidak muat pindah ke menu "Lainnya".

**Aksesibilitas.**
- Fokus keyboard terlihat jelas.
- Kontras teks AA.
- Semua aksi bisa dicapai dengan keyboard.
- `prefers-reduced-motion` dihormati.

Gerak hanya untuk menjawab aksi pengguna, dan satu kilatan saat alert baru masuk di layar NOC.

## 7. Kerangka aplikasi

**Rail** (lihat mockup). Logo GNC NMS di atas, lalu tiga kelompok:

| Kelompok | Isi |
|---|---|
| Pemantauan | Ringkasan, Perangkat, Peta jaringan, Alert (badge jumlah alert yang belum diakui), Cari klien, Laporan |
| Pengaturan | Aturan alert, Kanal notifikasi, Kredensial |
| Administrasi | Pelanggan, Poller SNMP, Pengguna |

"Ciutkan menu" ada di bawah; pilihannya disimpan di browser. Item yang tidak boleh
dibuka suatu peran tidak ditampilkan, seperti aturan yang berlaku sekarang.

**Bilah atas**
- **Pencarian global** ("Cari perangkat, IP, MAC atau klien", Ctrl K atau `/`).
  - Hasil dikelompokkan: Perangkat (nama, IP, sysName), Klien (MAC, IP, hostname, dari pencarian klien yang ada), Pelanggan.
  - Panah atas dan bawah memilih hasil, Enter membuka, Esc menutup.
  - Endpoint baru `GET /api/v1/search?q=` dalam cakupan pengguna, maksimal 8 hasil per kelompok.
- **Indikator koneksi langsung** dari SSE: "Langsung" (titik hijau), "Menyambung ulang" (kuning), "Terputus" (merah).
- **Pilihan pelanggan.** Hanya staf GNC yang melihat select ini ("Semua pelanggan" atau satu pelanggan); menggantikan filter pelanggan yang ada. Pengguna pelanggan melihat nama pelanggannya tanpa select.
- **Lonceng.** Angka = alert yang belum diakui. Panel turun berisi 10 alert aktif terbaru dan tautan "Semua alert".
- **Avatar.** Nama dan peran ("Administrator / Admin platform"). Menunya: Profil, Bahasa, Keluar.

## 8. Halaman

Semua halaman memakai lebar penuh dengan padding 32 px. Formulir memakai grid dua
kolom di dalam panel (lihat `dasar-tambah-perangkat.png`), tidak lagi menempel kiri dengan lebar 860.

**Ringkasan** (`advance-ringkasan.png`)
- Judul dengan ringkasan satu kalimat, dan tombol "Mode layar NOC".
- Strip status enam segmen: Down, Tak terjangkau (dengan keterangan "ditahan, induknya down"), Peringatan, Up, Alert aktif (berapa yang sudah diakui), dan Ketersediaan bulan ini dengan target (2b). Segmen bisa diklik dan membuka daftar Perangkat atau Alert dengan filter tersebut.
- Panel kiri: Peta jaringan (bagian 12), lalu Ketersediaan per pelanggan (2b). Untuk pengguna pelanggan, panel ini menampilkan per perangkat.
- Panel kanan: Perlu tindakan (bagian 9.4), lalu Prediksi kapasitas (2c), 5 item terdekat.

**Perangkat** (`dasar-perangkat.png`)
- Kolom tabel: status, nama + IP, pelanggan + lokasi, vendor + model + OS, uptime, latensi 24 jam (sparkline + nilai), polling terakhir, menu baris.
- Kontrol: pencarian, segmen status dengan jumlah, filter vendor dan lokasi, paginasi.
- Tombol "Pindai subnet" dan "Tambah perangkat".
- Baris bermasalah diberi latar status.
- Sparkline latensi diambil sekali per halaman lewat satu kueri gabungan, bukan satu kueri per baris.

**Tambah dan ubah perangkat** (`dasar-tambah-perangkat.png`)
- Tab "Satu perangkat" dan "Pindai subnet".
- Bagian Identitas, Akses, dan Penempatan, masing-masing dengan penjelasan di kiri.
- Panel samping "Sebelum menambah". Kotak firewall menampilkan "UDP 161 dari server GNC NMS ke {IP yang diisi}"; IP server tidak ditebak.
- Tombol simpan yang nonaktif selalu disertai alasannya.
- Mendukung isian awal dari URL (`?ip=&hostname=&tenant=&parent=`), dipakai tombol "Pantau" (2d).

**Detail perangkat** (`advance-detail-perangkat.png`)
- Breadcrumb Perangkat › lokasi › nama.
- Baris judul: nama, status + lama, IP, pelanggan, model + OS.
- Aksi: SNMP walk, Polling sekarang, Ubah perangkat, dan menu (Hapus, Reset pin API).
- Baris sensor (bagian 9.2).
- Tab: Ringkasan, Port, Grafik, Sensor, Tabel poller (bila ada), Tetangga (2d), Klien (bila ada), Kejadian.
- Tab Ringkasan berisi panel port (9.1), grafik trafik port terpilih dengan penanda (9.3), Tetangga terhubung (2d), dan Kejadian terbaru.

**Peta jaringan.** Bagian 12.

**Alert.**
- Tab Aktif, Diakui, Selesai.
- Akar masalah dikelompokkan (9.4), Akui, durasi berjalan, dan pencarian.

**Laporan.** Tab "Ketersediaan" (2b) dan "Kapasitas" (2c).

**Halaman lain** diubah ke sistem baru tanpa mengubah perilakunya: Cari klien, Aturan
alert, Kanal notifikasi, Kredensial, Pelanggan, Poller SNMP, Pengguna, Profil, dan
Masuk. Pengecualian: halaman Pelanggan mendapat kolom target SLA (2b).

## 9. Fitur dari data yang sudah ada (2a)

### 9.1 Panel port

Tujuannya: gambar muka perangkat dengan setiap port fisik diberi warna utilisasi.

- **Port yang ditampilkan.** Port fisik saja, yaitu ifType 6, 62, 117, atau nama berawalan
  `sfp`, `qsfp`, `ether`, `ge-`, `xe-`, `Gi`, `Te`, `Fa`, `Eth`, atau `TwentyFive`.
  VLAN, loopback, tunnel, bridge, dan agregasi tidak masuk.
- **Kelompok.** Nama port dipecah menjadi awalan + jalur angka (misalnya
  `Gi` + `1/0/48`). Kelompok = awalan + semua angka kecuali yang terakhir. Angka
  pertama jalur yang berbeda pada perangkat bertumpuk (stack) digambar sebagai baris
  muka terpisah.
- **Susunan.** Kelompok dengan lebih dari 4 port digambar dua baris (ganjil di atas,
  genap di bawah) dalam blok 12 port. Kelompok kecil (SFP, uplink) diletakkan di kanan.
  Label pada port adalah angka terakhirnya.
- **Warna.** Utilisasi = maksimum(masuk, keluar) / kecepatan.

  | Kondisi | Tampilan |
  |---|---|
  | Di bawah 10% | Hijau muda |
  | 10 sampai 50% | Hijau |
  | 50 sampai 80% | Kuning |
  | Di atas 80% | Merah |
  | Admin up tetapi oper down | Abu-abu "Tidak terhubung" |
  | Admin down | Garis putus "Admin down" |
  | Kecepatan 0 tetapi up | Netral, "kecepatan tidak diketahui" |

  Legenda selalu tampil.
- **Port sebagai tombol.** Saat kursor diarahkan atau port difokus, tooltip menampilkan:
  nama + alias, kecepatan, keluar dan masuk (Mbps dan %), error dan discard 24 jam,
  dan tetangga (2d). Klik memilih port untuk grafik di bawahnya.
- **Cadangan.** Lebih dari 96 port fisik, atau tidak ada nama yang bisa dipecah:
  panel diganti tabel port ringkas.

### 9.2 Baris sensor

Enam kotak, masing-masing nilai sekarang + sparkline 24 jam: CPU, Memori, Suhu
(tertinggi), Latensi, Packet loss, dan Port aktif ("38 dari 52", ditambah jumlah admin
down). Kotak tanpa data disembunyikan. Klik membuka tab Grafik pada metrik itu.

### 9.3 Penanda pada grafik

Berlaku di semua grafik perangkat dan port:
- **Garis vertikal kejadian.** `rebooted` ("Reboot"), `became_down` dan `became_up`.
- **Pita merah muda.** Selama alert untuk subjek grafik itu aktif. Alert perangkat berlaku di semua grafik perangkat; alert port hanya di grafik port itu.
- **Garis ambang alert.** Bila ada aturan aktif yang berlaku untuk perangkat ini, garis ambangnya digambar dengan label "Ambang alert 90%":
  - `if_util_high` di grafik trafik, sebesar ambang × kecepatan port;
  - `cpu_high` di grafik CPU;
  - `mem_high` di grafik memori;
  - `temp_high` di grafik suhu.

Endpoint baru `GET /api/v1/devices/{id}/thresholds` mengembalikan ambang per jenis
aturan yang berlaku untuk perangkat ini. Cakupan aturan diselesaikan di server.

### 9.4 Akar masalah dan Akui

- **Akar masalah.** Alert `device_down` menampilkan berapa perangkat turunannya
  (lewat `parent_id`, rekursif) yang sedang tak terjangkau karena induk down:
  "Akar masalah: N perangkat di belakangnya ikut tak terjangkau, alertnya ditahan".
  Daftarnya bisa dibuka. Perilaku mesin status dan mesin alert tidak berubah, karena
  keduanya sudah menahan alert perangkat yang tak terjangkau. Daftar alert menambah
  field `held_devices` (id, nama).
- **Induk lintas pelanggan** (diputuskan GNC). Staf GNC (platform_admin, noc) boleh
  memilih perangkat induk dari pelanggan lain, misalnya router core atau POP milik GNC
  untuk perangkat pelanggan. tenant_admin tetap hanya bisa memilih induk dari
  pelanggannya sendiri, dan perubahan yang dia simpan tidak boleh menghapus atau
  mengganti induk lintas pelanggan yang dipasang staf.
  - Mesin status dan penahanan alert memakai induk itu apa adanya. Jadi kalau core GNC
    down, perangkat pelanggan di belakangnya menjadi tak terjangkau dan alertnya ditahan
    di bawah satu akar masalah.
  - `held_devices` hanya memuat perangkat dalam cakupan pengguna yang melihat. Jumlah
    yang di luar cakupan disebut tanpa nama ("dan 12 perangkat lain").
  - Pengguna pelanggan yang perangkatnya ditahan melihat alasan "Induk di luar cakupan
    Anda sedang down", tanpa nama, IP, atau status perangkat GNC.
  - Di peta, induk lintas pelanggan menghubungkan kelompok-kelompok lokasi pada cakupan
    "Semua pelanggan". Pada cakupan satu pelanggan, induk itu muncul sebagai satu simpul
    netral "Jaringan GNC" tanpa detail.
  - Pemilih induk di formulir perangkat: staf melihat perangkat semua pelanggan,
    dikelompokkan per pelanggan; pengguna pelanggan hanya melihat perangkat pelanggannya.
  - Siklus induk (A induk B, B induk A, lintas pelanggan juga) ditolak saat menyimpan.
- **Urutan Perlu tindakan.** Alert yang belum diakui lebih dulu, menurut keparahan, lalu
  yang terlama. Yang sudah diakui ditaruh di bawah dengan "Diakui {nama}, {jam}".
  Daftar alert menambah `acked_by_name`.
- **Tombol.** "Tangani" membuka halaman perangkat. "Akui" memakai endpoint yang ada,
  dengan hak akses `CanAck` yang ada.

### 9.5 Mode layar NOC

Rute `/noc` di luar kerangka biasa, tema gelap, untuk TV 1920×1080. Tetap terbaca di 1366×768.

- **Kepala.** Logo, cakupan ("Semua pelanggan, N perangkat di M lokasi"),
  "Layar X dari Y", jam besar, dan tanggal (WIB).
- **Layar 1, Ringkasan.**
  - Angka besar Down, Tak terjangkau, Peringatan, Up, dan Ketersediaan bulan ini (2b).
  - Alert aktif dengan timer berjalan (mono) dan tanda diakui.
  - Kotak per pelanggan, yang bermasalah di depan. Satu sel per perangkat berwarna status; di atas 200 perangkat, sel diganti batang proporsi status.
  - **Link tersibuk**: 5 port dengan utilisasi tertinggi, dengan batang dan nilai.
  - Ticker kejadian di bawah.
- **Layar 2.** Peta jaringan penuh, mode Status.
- **Layar 3.** Ketersediaan bulan ini per pelanggan (2b).
- **Navigasi.**
  - Layar berputar setiap 30 detik.
  - ← dan → berpindah layar; Spasi menjeda; F masuk layar penuh.
  - `?layar=N` mengunci satu layar; `?putar=0` mematikan putaran.
  - Cakupan pelanggan ikut pilihan di aplikasi (`?pelanggan=`).
- **Data.** Pembaruan datang lewat SSE yang ada. Alert baru berkedip sekali.
- **Sesi.** Sesi login menjadi bergeser: setiap permintaan yang terautentikasi
  memperpanjang `expires_at` ke sekarang + 7 hari, paling sering sekali per jam. TV
  NOC tidak keluar sendiri selama dipakai; sesi yang menganggur 7 hari tetap habis.
  Disarankan akun khusus berperan viewer atau NOC.

## 10. Ketersediaan dan Laporan SLA (2b)

### Data
- **Target SLA.** Kolom `tenants.sla_target NUMERIC(6,3) NOT NULL DEFAULT 99.5`,
  rentang 90 sampai 100. Diubah di halaman Pelanggan oleh platform_admin dan noc saja,
  karena SLA adalah kontrak GNC dengan pelanggan.
- **Periode status.** Tabel `device_status_periods`: tenant_id, device_id, status
  (`up`/`down`/`unreachable`), started_at, ended_at (null = masih berlangsung).
  - Periode baru ditulis saat status terkonfirmasi berubah, di tempat yang sama dengan
    pencatatan kejadian `became_up`/`became_down`/`unreachable`. Periode sebelumnya
    ditutup dalam transaksi yang sama.
  - Perangkat dinonaktifkan atau dihapus: periode berjalan ditutup.
  - **Riwayat tetap ada setelah perangkat dihapus.** `device_status_periods` tidak
    ikut terhapus (`device_id` menjadi null) dan menyimpan salinan nama perangkat.
    Dengan begitu, menghapus perangkat yang bermasalah tidak memperbaiki SLA bulan lalu.
  - **Waktu GNC NMS sendiri mati tidak dihitung.** Scheduler menulis detak tiap
    menit selama polling berjalan. Detak yang hilang lebih dari 3 menit (server
    mati, restart, poller macet) dicatat di tabel `monitor_gaps`. Selang itu
    dikeluarkan dari waktu terpantau semua perangkat. Bila GNC NMS sendiri yang
    kehilangan jalur jaringan, waktu itu tetap dihitung, karena tidak bisa
    dibedakan dari gangguan sungguhan tanpa pengaturan tambahan.
  - Peringatan dihitung up, karena status terkonfirmasi mengabaikan peringatan yang belum pasti.
- **Isi awal.** Saat pertama berjalan setelah migrasi, periode dibangun dari log
  kejadian `became_up`/`became_down`/`unreachable` yang sudah ada. Bulan dengan data
  sebagian diberi catatan "Data mulai {tanggal}".
- **Retensi.** 24 bulan.

### Rumus
- Ketersediaan perangkat per hari = detik up / (detik up + down + tak terjangkau).
  - Hari dipotong pada pukul 00.00 `GNC_TIMEZONE`.
  - Hari ini dipotong sampai saat ini.
  - Hari tanpa waktu terpantau tidak diberi nilai (batang kosong).
- Tak terjangkau dihitung tidak tersedia: dari sisi pelanggan layanannya terputus.
  Laporan tetap memisahkan lama down dan lama tak terjangkau.
- Ketersediaan pelanggan (per hari dan per bulan) = jumlah detik up seluruh perangkat /
  jumlah detik terpantau seluruh perangkat.
- **Lama gangguan pelanggan.** Gabungan selang waktu ketika setidaknya satu perangkat
  down atau tak terjangkau, bukan jumlah jam-perangkat. Tooltip menjelaskan definisinya.
- **Warna batang harian.**

  | Kondisi | Warna |
  |---|---|
  | Tanpa gangguan | Hijau |
  | Ada gangguan tetapi hari itu masih di atas target | Kuning |
  | Di bawah target | Merah |
  | Belum terjadi atau tidak terpantau | Kosong |

### Tampilan
- **Laporan › Ketersediaan.**
  - Pemilih bulan: bulan ini sampai 24 bulan ke belakang.
  - Tabel per pelanggan: nama, target, 31 batang harian, tercapai (merah bila di bawah target), lama gangguan.
  - Klik pelanggan membuka rincian per perangkat dengan batang harian dan 5 gangguan terlama bulan itu (mulai, lama, status, alasan).
  - Pengguna pelanggan langsung melihat rincian pelanggannya.
  - "Unduh CSV": per perangkat per hari, menit up/down/tak terjangkau dan persen.
  - "Cetak": CSS cetak A4 dengan kepala "Laporan ketersediaan {pelanggan}, {bulan}".
- **Ringkasan.** Segmen strip status dan panel "Ketersediaan per pelanggan" (4 pelanggan terburuk bulan ini, tautan "Laporan SLA").
- **Layar NOC.** Layar 3.

## 11. Prediksi kapasitas (2c)

- **Job latar tiap jam.** Untuk setiap seri kandidat, ambil maksimum harian 30 hari
  terakhir dari VictoriaMetrics, dengan hari menurut `GNC_TIMEZONE`.
- **Kandidat dan ambang**

  | Kandidat | Ambang | Teks |
  |---|---|---|
  | Pool DHCP (`gnc_dhcp_pool_used_percent`) | 100% | "Penuh" |
  | Utilisasi port, yaitu maksimum(masuk, keluar) / kecepatan, untuk port up berkecepatan > 0 | Ambang aturan `if_util_high` yang berlaku, atau 80% | |
  | Memori | Ambang `mem_high` yang berlaku, atau 90% | |

- **Rumus.**
  - Butuh minimal 7 titik harian.
  - Regresi linear biasa: titik tembus = hari ketika garis mencapai ambang.
  - Item ditampilkan bila kemiringan positif, tembus dalam 90 hari, dan R² ≥ 0,3.
  - Item yang sudah di atas ambang tidak ditampilkan, karena sudah ditangani alert.
- **Teks.**
  - Tembus dalam 14 hari: "Penuh ±N hari" atau "80% ±N hari".
  - Lebih jauh: tanggal ("80% pada 8 Jan").
  - Keterangan: perangkat, port atau pool, dan laju ("naik 2% per minggu").
- **Tabel.** `capacity_forecasts`: tenant_id, device_id, kind, subject, current, slope_per_day,
  threshold, crosses_at, r2, points, computed_at. Hasil satu putaran job menggantikan
  hasil putaran sebelumnya.
- **Tampilan.**
  - Panel Ringkasan: 5 item tercepat tembus. Bila tidak ada: "Tidak ada yang diperkirakan melewati ambang dalam 90 hari."
  - Laporan › Kapasitas: semua item, filter jenis dan pelanggan. Tiap item punya sparkline 30 titik dengan garis proyeksi putus-putus sampai ambang.

## 12. Peta jaringan dan tetangga

### 12.1 Peta dengan relasi induk (2a)

- **Simpul dan kelompok.**
  - Simpul = perangkat terpantau dalam cakupan.
  - Kelompok = kotak lokasi (`devices.location`; kosong = "Tanpa lokasi").
  - Pada "Semua pelanggan", label kelompok berbentuk "{pelanggan}, {lokasi}".
- **Garis.**
  - Relasi induk digambar sebagai garis tipis bertanda "Perangkat induk".
  - Setelah 2d, garis LLDP/CDP menggantikannya bila keduanya menghubungkan pasangan yang sama.
- **Tata letak.**
  - Otomatis berlapis dari atas ke bawah (dagre, kelompok lokasi sebagai simpul induk).
  - Mode "Atur tata letak" (bagi yang berhak): geser simpul dan kotak lokasi, lalu Simpan atau Batal. Ada juga "Atur ulang otomatis".
  - Posisi disimpan per cakupan di `map_layouts` (scope_key `all` atau `tenant:{id}`, positions JSONB, updated_by, updated_at).
  - Perangkat baru tanpa posisi diletakkan otomatis di dekat tetangganya.
- **Peta besar.** Bila lebih dari 60 simpul pada zoom "pas layar", tiap lokasi diringkas menjadi satu simpul (status terburuk + jumlah perangkat) sampai di-zoom atau diklik.
- **Navigasi.** Geser dan zoom dengan tetikus dan trackpad, tombol + dan −, dan "Pas ke layar".
- **Mode.**
  - Status: warna cincin simpul.
  - Utilisasi (2d): warna garis + label %, ambang 50 dan 80.
  - Latensi: cincin menurut RTT ICMP, ambang 10 dan 50 ms.
- **Panel samping.**
  - Klik simpul: status, IP, model, uptime, alert, dan tautan ke halaman perangkat.
  - Klik garis: kedua ujung, port, kecepatan, masuk dan keluar, utilisasi, sumber data.
- **Pencarian.** Kotak pencarian memusatkan dan menyorot perangkat yang dicari.
- **Pembaruan.** Status berubah langsung lewat SSE; utilisasi diperbarui setiap 60 detik.
- **Render.** SVG, sampai 500 simpul.
- **Panel di Ringkasan.** Komponen yang sama, tidak bisa diubah, dengan tautan "Buka peta".

### 12.2 Pengumpulan tetangga (2d)

- **Jadwal.** Setiap perangkat SNMP dikumpulkan setiap `GNC_TOPOLOGY_INTERVAL` (default 30m), dan juga saat "Polling sekarang".
- **Sumber** (semua yang menjawab digabung):
  - **LLDP-MIB.**
    - `lldpRemTable` (1.0.8802.1.1.2.1.4.1.1): chassis, port, deskripsi port, sysName, sysDesc, kemampuan.
    - `lldpRemManAddrTable` (1.0.8802.1.1.2.1.4.2.1): IP manajemen.
    - `lldpLocPortTable` (1.0.8802.1.1.2.1.3.7.1): memetakan nomor port lokal ke ifIndex lewat nama atau deskripsi.
    - `lldpLocChassisId` (1.0.8802.1.1.2.1.3.2): disimpan di `devices.lldp_chassis_id` untuk pencocokan.
  - **CISCO-CDP-MIB** `cdpCacheTable` (1.3.6.1.4.1.9.9.23.1.2.1.1): ifIndex lokal, alamat, deviceId, port, platform.
  - **MikroTik.** RouterOS API `/ip/neighbor` bila ada kredensial API. Bila tidak, tabel tetangga MIKROTIK-MIB (`mtxrNeighbor…`); builder memverifikasi OID kolomnya terhadap MIB resmi.
- **Tabel `neighbors`.**
  - Kolom: tenant_id, device_id, local_port_id, local_port_name, protocol (`lldp`/`cdp`/`mndp`), remote_chassis_id, remote_sys_name, remote_port, remote_port_descr, remote_mgmt_ip, remote_platform, remote_device_id, remote_port_id, first_seen, last_seen.
  - Unik per (device_id, protocol, local_port_name, remote_chassis_id, remote_port).
  - Tidak terlihat di pengumpulan terakhir yang berhasil = "hilang sejak {waktu}". Setelah 7 hari, dihapus.
- **Pencocokan perangkat jauh** (urut, pertama yang cocok dipakai):
  1. IP manajemen = `devices.ip`.
  2. Chassis ID = `devices.lldp_chassis_id` atau MAC salah satu port perangkat.
  3. sysName (huruf kecil, tanpa domain) = sys_name atau hostname.

  Pencocokan boleh lintas pelanggan (misalnya core milik GNC dengan router
  pelanggan), tetapi tampilannya disaring menurut cakupan (bagian 13).
- **Pencocokan port jauh.** Berdasarkan nama, lalu deskripsi, lalu alias, lalu MAC.
- **Garis peta.**
  - Pasangan (perangkat, port) yang dilaporkan dari dua sisi digabung menjadi satu garis.
  - Utilisasi = maksimum utilisasi kedua ujung yang kecepatannya diketahui.
  - Garis putus abu-abu = port down atau tetangga hilang.
- **Tab Tetangga.**
  - Kolom: port lokal, tetangga (tautan bila terpantau; bila tidak: "belum dipantau" + tombol "Pantau"), port tetangga, protokol, IP (mono), platform, terakhir terlihat.
  - "Pantau" membuka Tambah perangkat dengan isian awal: IP, nama, pelanggan yang sama, dan perangkat ini sebagai induk.
- **Di peta.** Tetangga yang belum dipantau tersembunyi. Pilihan "Tampilkan tetangga yang belum dipantau" menampilkannya sebagai simpul berongga.

## 13. Hak akses dan isolasi pelanggan

| Aksi | Siapa |
|---|---|
| Melihat Ringkasan, peta, laporan, layar NOC, pencarian | Semua peran, dalam cakupannya |
| Akui alert | `CanAck` yang ada |
| Mengubah target SLA | platform_admin, noc |
| Menyimpan tata letak peta | platform_admin dan noc (semua cakupan); tenant_admin (cakupan pelanggannya) |
| Memilih induk dari pelanggan lain | platform_admin, noc |

Aturan isolasi:
- **Tetangga lintas pelanggan.** Bila perangkat jauh di luar cakupan pengguna, tetangga
  ditampilkan hanya dengan data yang dilaporkan perangkatnya sendiri (nama, port, IP),
  tanpa status dan tanpa tombol "Pantau".
- **Induk lintas pelanggan.** Hanya keberadaan dan status "down" yang terlihat dari sisi
  pelanggan, tanpa identitas (bagian 9.4).
- **Pencarian, laporan, prediksi, dan peta** memakai `Scope` yang sama. Uji cakupan
  untuk setiap endpoint baru mengikuti pola `internal/api/api_test.go`.

## 14. API dan skema baru

**API**
- `GET /api/v1/search?q=`
- `GET /api/v1/devices/{id}/thresholds`
- Alert: tambahan field `held_devices` dan `acked_by_name`
- `GET /api/v1/topology?tenant=`: simpul, garis, kelompok, posisi tersimpan
- `PUT /api/v1/topology/layout`
- `GET /api/v1/availability?month=YYYY-MM`: per pelanggan per hari
- `GET /api/v1/availability/{tenantId}?month=`: per perangkat, plus gangguan terlama
- `GET /api/v1/availability.csv?month=&tenant=`
- `PATCH /api/v1/tenants/{id}`: tambahan field `sla_target`
- `GET /api/v1/forecasts`
- `GET /api/v1/devices/{id}/neighbors`
- Sparkline gabungan untuk daftar perangkat. Bentuknya diserahkan ke builder, tetapi harus satu kueri per halaman.

**Skema**
- Kolom baru: `tenants.sla_target`, `devices.lldp_chassis_id`.
- Tabel baru: `device_status_periods`, `monitor_gaps`, `capacity_forecasts`, `neighbors`, `map_layouts`.

**Konfigurasi baru**
- `GNC_TIMEZONE`: default `Asia/Jakarta`.
- `GNC_TOPOLOGY_INTERVAL`: default `30m`, minimum `5m`.

## 15. Pengujian dan verifikasi

- **Go.**
  - Kalkulator ketersediaan: potong hari di zona waktu lain, potong sampai sekarang, celah tidak terpantau, gabungan selang gangguan.
  - Penulisan periode dari transisi status, dan isi awal dari kejadian.
  - Regresi dan tanggal tembus, termasuk syarat 7 titik dan R².
  - Parser LLDP, CDP, dan MikroTik dengan data snmpsim.
  - Pencocokan perangkat dan port, penggabungan garis dua arah, dan sesi bergeser.
  - Uji cakupan pelanggan untuk setiap endpoint baru.
- **Web** (modul murni, `node --test`).
  - Pemecah nama port dan susunan panel port: nama Cisco, MikroTik, Ruijie, Aruba, Juniper, dan stack.
  - Model peta: kelompok, aturan ringkas di atas 60 simpul, penggabungan garis.
  - Status batang harian, teks prediksi, pengelompokan hasil pencarian, dan putaran layar NOC.
- **Data contoh dev stack.**
  - snmpsim mendapat walk LLDP/CDP agar perangkat contoh membentuk topologi seperti mockup.
  - Seed dev membuat riwayat status 30 hari dan seri metrik 30 hari untuk prediksi.
  - Seed ini hanya untuk dev, tidak pernah untuk produksi.
- **Visual.**
  - Tangkapan Playwright untuk setiap halaman di 1920×1080 dan 1366×768, serta layar NOC, dibandingkan berdampingan dengan mockup.
  - Daftar periksa anti-template dari `DESIGN.md` dijalankan sebelum tiap bagian dinyatakan selesai.

## 16. Diserahkan ke builder

- Struktur komponen dan pembagian file CSS.
- Bentuk persis respons API selain field yang disebut di atas.
- Penyetelan kueri VictoriaMetrics dan SQL.
- Detail tata letak cetak.
- Cara mengalirkan pembaruan SSE ke peta dan layar NOC.

Semua itu harus mengikuti nilai di dokumen ini dan `DESIGN.md`.

## 17. Keputusan yang dibuat Claude (mohon diperiksa GNC)

1. **"Link tersibuk" di layar NOC.** Panel "Trafik backbone" di mockup diganti menjadi
   "Link tersibuk" (5 port tersibuk). "Backbone" belum punya definisi data; menandai
   port backbone butuh pengaturan baru.
2. **Tak terjangkau dihitung tidak tersedia** dalam SLA. Lama down dan lama tak
   terjangkau tetap dipisah di laporan.
3. **Lama gangguan pelanggan** = waktu ketika setidaknya satu perangkatnya bermasalah,
   bukan jumlah jam-perangkat.
4. **Target SLA hanya diubah staf GNC.** Default 99,5%.
5. **Sesi login menjadi bergeser** (diperpanjang selama dipakai, habis setelah 7 hari
   menganggur), agar TV NOC tidak keluar sendiri setiap minggu.
6. **Menu "Laporan SLA" menjadi "Laporan"** dengan tab Ketersediaan dan Kapasitas.
7. **Prediksi tidak menampilkan baris "Aman".** Hanya yang akan tembus dalam 90 hari.
8. **Duplex tidak ditampilkan** di tooltip port, karena belum dikumpulkan; kecepatan tetap ditampilkan.
9. **Peta mengelompokkan perangkat menurut kolom Lokasi** yang sudah ada di formulir
   perangkat. Bila kosong, dipakai sysLocation dari perangkat.
10. **Riwayat SLA perangkat yang dihapus tetap dihitung** di bulan-bulan yang sudah lewat.
11. **Waktu GNC NMS mati tidak dihitung** dalam SLA. Waktu GNC NMS kehilangan jalur
    jaringannya sendiri tetap dihitung.

Diputuskan GNC saat pemeriksaan dokumen: staf GNC boleh memasang perangkat induk dari
pelanggan lain (bagian 9.4).
