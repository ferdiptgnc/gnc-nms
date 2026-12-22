# GNC NMS Tahap 1c — Klien aktif — Desain singkat

- Tanggal: 2026-12-22
- Status: disetujui GNC (2026-12-22)
- Acuan utama: `docs/superpowers/specs/2026-12-20-fase1-poller-universal-design.md`
  bagian 10–15 dan 17. Dokumen ini hanya mencatat keputusan tambahan untuk tahap 1c.
  Bila ada yang bertentangan, desain Fase 1 yang berlaku kecuali butir yang disebut
  di sini.

## 1. Maksud

Menjawab pertanyaan NOC "siapa yang terhubung di router pelanggan X, dan sampai
kapan" tanpa login Winbox, dengan riwayat "terakhir terlihat" 30 hari.

## 2. Lingkup

Sesuai tabel tahap di desain Fase 1 (bagian 5, baris 1c):

- kredensial RouterOS API dan pin sertifikat;
- kolektor Klien (DHCP lewat RouterOS API; hotspot, wireless, CAPsMAN dari poller
  SNMP yang sudah ada);
- tab **Klien** di halaman perangkat dan halaman **Cari klien**;
- alert **Pool DHCP penuh** (`dhcp_pool_usage`).

Non-tujuan dan anti-tujuan tetap seperti desain Fase 1 bagian 3.

## 3. Pendekatan untuk daftar DHCP

| Pilihan | Untung | Rugi | Keputusan |
|---|---|---|---|
| RouterOS API biner (8729 TLS / 8728) | Jalan di RouterOS v6 dan v7; library Go matang | Tiap router perlu disiapkan sekali (sertifikat, api-ssl, user read-only) | **Dipilih** |
| RouterOS REST API | HTTP biasa | Hanya v7; router v6 pelanggan tertinggal | Ditolak |
| SNMP saja | Tanpa kredensial baru | MIB MikroTik hanya punya jumlah lease, bukan daftarnya | Ditolak |

## 4. Keputusan tambahan (dibuat builder, disetujui GNC)

1. **Library** `github.com/go-routeros/routeros/v3` v3.0.1 (MIT), satu-satunya
   dependensi baru. Koneksi TLS memverifikasi SHA-256 sertifikat router terhadap pin
   yang tersimpan (pin pertama disimpan saat koneksi pertama berhasil, sesuai bagian
   11.1).
2. **Router tiruan**: server kecil yang berbicara protokol sentence RouterOS di atas
   TLS dengan sertifikat uji. Dipakai di tes dan di dev stack. Data demo memberi
   `mikrotik-edge-01` kredensial RouterOS sehingga tab Klien di demo dan smoke test
   menampilkan lease DHCP dan pool.
3. **Sisa waktu hotspot** tetap tersembunyi sampai satuannya dipastikan di router
   asli (desain Fase 1 bagian 17.1). Klien hotspot tampil tanpa waktu habis.
4. **Klien dari SNMP** diisi dari hasil run poller tabel yang punya `feeds_clients`
   (`hotspot`, `wireless`, `capsman`), hanya setelah run berhasil. Baris tanpa MAC
   dilewati.
5. **Satu rencana** dengan urutan kerja:
   1. Migrasi: tabel `clients`, `api_credentials`, kolom `devices.api_credential_id`
      dan `devices.api_cert_sha256`.
   2. Klien RouterOS dengan pin sertifikat, hanya tiga perintah baca (lease, pool,
      pool terpakai), beserta router tiruan.
   3. API kredensial dan halaman Kredensial (jenis SNMP atau RouterOS API, panduan
      penyiapan router).
   4. Form perangkat: pilih kredensial RouterOS, status pin, tombol reset pin.
   5. Pengambil lease DHCP dan pool tiap 5 menit, deret
      `gnc_dhcp_pool_used_percent`.
   6. Klien dari poller hotspot, wireless, CAPsMAN.
   7. API pencarian klien, audit pencarian tim GNC, penghapusan 30 hari setelah
      terakhir terlihat.
   8. Tab Klien.
   9. Halaman Cari klien.
   10. Alert Pool DHCP penuh (bawaan 90%) di form aturan.
   11. Data demo, smoke test, dokumentasi.

## 5. Daftar cek di router asli sebelum rilis

Tidak bisa dijangkau dari lingkungan build; GNC menjalankannya di satu router v6 dan
satu router v7:

1. Properti lease `active-address`, `active-mac-address`, `host-name`, `status`,
   `expires-after`, `last-seen`, `server` ada di kedua versi (bagian 17.4).
2. `/ip/pool/print` dan `/ip/pool/used/print` mengembalikan `ranges` dan daftar
   terpakai per pool.
3. Perintah penyiapan router di bagian 11.1 jalan apa adanya, dan user `gnc-ro`
   hanya bisa membaca (bagian 17.5).
4. Satuan `mtxrHotspotActiveUserValidTillTime` (bagian 17.1).
5. Klien wireless paket `wifi` di v7 tampil atau tidak di `mtxrWlRtabTable`
   (bagian 17.2).

## 6. Diserahkan ke builder

Nama tipe dan fungsi, susunan berkas, bentuk respons API, teks UI di luar yang
disebut desain Fase 1, dan cara router tiruan dijalankan di dev stack.
