# GNC NMS — Dokumen Desain

- Tanggal: 2026-12-17
- Status: disetujui (arah multi-pelanggan dipilih oleh GNC)
- Nama kerja: **GNC NMS** (nama produk final menunggu keputusan GNC)

## 1. Maksud dan alasan

GNC membutuhkan aplikasi monitoring jaringan sendiri yang setara LibreNMS dalam
fungsi inti, tetapi:

1. **Disediakan GNC untuk banyak pelanggan.** Tiap pelanggan hanya boleh melihat
   perangkat, grafik, dan alert miliknya. Tim NOC GNC bisa melihat semua
   pelanggan yang ditugaskan kepadanya.
2. **Berciri khas GNC:** antarmuka Bahasa Indonesia (dengan opsi English),
   branding GNC, dukungan kelas satu untuk Cisco, MikroTik, Ruijie, Fortinet, dan
   Aruba, serta alert lewat WhatsApp dan Telegram.
3. **Memperbaiki kelemahan LibreNMS** yang banyak dikeluhkan penggunanya (bagian 4).

Kode ditulis sendiri dari nol. LibreNMS berlisensi GPL-3; kita hanya meniru
*fitur* dan memakai *fakta* teknis (OID dari MIB vendor), bukan menyalin kode,
sehingga GNC bebas menentukan lisensi produknya.

## 2. Pengguna dan model tenant

| Peran | Siapa | Bisa apa |
|---|---|---|
| `platform_admin` | Admin GNC | Semua tenant, kelola tenant dan pengguna, pengaturan global |
| `noc` | Operator NOC GNC | Melihat dan menangani alert untuk tenant yang ditugaskan |
| `tenant_admin` | Admin pelanggan | Kelola perangkat, rule alert, kanal notifikasi, pengguna di tenant-nya |
| `tenant_viewer` | Staf pelanggan | Hanya melihat |

- **Tenant = satu pelanggan.** Setiap baris data (perangkat, port, alert, rule,
  kanal, kredensial SNMP) memiliki `tenant_id`. Setiap deret metrik di
  VictoriaMetrics memiliki label `tenant`.
- Satu perangkat milik tepat satu tenant.
- Isolasi ditegakkan di **lapisan repository/query server**, bukan di UI.
  Akses lintas tenant menghasilkan 404 (tidak membocorkan bahwa objek ada).
- Klien tidak pernah mengirim query metrik mentah (PromQL). Server menyusun
  query dan selalu menambahkan filter `tenant`.

## 3. Tujuan, non-tujuan, anti-tujuan

### Tujuan tahap pertama (MVP, sesi ini)
- Login, peran, multi-tenant dengan isolasi yang teruji.
- Inventaris perangkat: tambah manual dan **auto-discovery subnet** (CIDR).
- Polling ICMP (latency/loss) dan SNMP v1/v2c/v3 setiap **60 detik** (LibreNMS
  bawaan 5 menit).
- Deteksi vendor/OS otomatis untuk Cisco IOS/IOS-XE/NX-OS, MikroTik RouterOS,
  Ruijie, FortiGate, Aruba (ArubaOS/Instant/CX); perangkat lain lewat SNMP generik.
- Metrik: uptime, status dan trafik interface (64-bit), error/discard, CPU,
  memori, suhu, voltase (MikroTik), sesi (FortiGate).
- Grafik interaktif di browser (zoom, preset rentang waktu) langsung dari
  VictoriaMetrics, tanpa Grafana.
- Alert dasar dengan perbaikan anti-alert-palsu (bagian 10), kanal Telegram,
  WhatsApp, email, webhook.
- Dashboard ringkas yang memperbarui diri secara live (SSE).
- Bisa dijalankan dengan Docker Compose.

### Tujuan tahap berikutnya (roadmap)
- Collector remote (binary sama, mode `collector`) dengan buffer saat WAN putus.
- Topologi otomatis (LLDP/CDP/MNDP) dan peta dengan warna utilisasi link.
- Driver API vendor: RouterOS API (CAPsMAN client, queue, PPPoE/hotspot),
  FortiGate REST (SD-WAN, VPN), Aruba (AP dan client).
- Backup konfigurasi beserta diff, NetFlow/sFlow/IPFIX, laporan SLA PDF,
  eskalasi dan jadwal piket, branding per tenant, deteksi anomali/baseline.

### Non-tujuan MVP
NetFlow, backup konfigurasi, peta topologi, collector remote, aplikasi mobile,
WMI, billing 95th percentile. Semua dirancang agar bisa ditambahkan tanpa
membongkar fondasi.

### Anti-tujuan (gagal walau "jalan")
- Pelanggan bisa melihat data pelanggan lain, sekecil apa pun.
- Alert palsu membanjiri (down palsu saat reboot, flapping tanpa henti).
- Grafik bolong tanpa penjelasan.
- Harus memasang Grafana hanya untuk melihat grafik.
- Rule alert yang mengharuskan menulis SQL.

## 4. Kelemahan LibreNMS dan jawaban GNC NMS

| Kelemahan LibreNMS (sumber: dokumentasi dan forum LibreNMS) | Jawaban GNC NMS |
|---|---|
| Data di RRD: resolusi makin kasar, tiap poller butuh storage bersama | VictoriaMetrics: resolusi penuh tersimpan lama, query fleksibel |
| InfluxDB/Prometheus hanya ekspor; grafik tetap dari RRD, perlu Grafana | Grafik interaktif bawaan langsung dari time-series DB |
| Poller PHP sering tidak selesai dalam siklus, grafik bolong | Poller Go konkuren (worker pool), interval 60 detik, durasi poll dicatat dan poll yang terlambat ditandai eksplisit |
| Distributed poller "not intended for remote polling" | Collector remote ringan (roadmap) dengan buffer, kirim lewat HTTPS |
| Rule alert berbasis SQL, rapuh | Rule builder terstruktur tanpa SQL |
| Down palsu saat reboot, flapping | Konfirmasi ulang sebelum DOWN, deteksi reboot via sysUpTime, deteksi flapping |
| Banyak alert untuk satu masalah | Dependensi induk-anak: anak di belakang induk yang down ditandai "tidak terjangkau", bukan alert terpisah |
| Multi-tenant terbatas | Tenant sebagai konsep inti sejak awal |
| NetFlow dan backup konfigurasi butuh alat eksternal | Dibangun ke dalam produk (roadmap) |
| Tidak ada WhatsApp; data MikroTik CAPsMAN dan Ruijie wireless minim | Kanal WhatsApp bawaan; driver vendor prioritas |
| Tampilan dinilai kuno, banyak halaman perlu refresh | UI modern React, update live via SSE |

## 5. Pendekatan yang dipertimbangkan

| Pendekatan | Kelebihan | Kekurangan |
|---|---|---|
| A. Fork LibreNMS lalu modifikasi | Cepat mendapat 835 definisi OS dan semua fitur | Mewarisi PHP poller dan RRD (akar masalah), wajib GPL, multi-tenant sulit ditanam |
| B. Rakit dari OSS (snmp_exporter + Prometheus + Alertmanager + Grafana + Oxidized) dengan portal GNC | Komponen matang | Banyak bagian bergerak, multi-tenant dan UX terpecah, sulit diberi ciri khas |
| **C. Bangun baru: Go + PostgreSQL + VictoriaMetrics + React** | Memperbaiki arsitektur dari akar, multi-tenant dari awal, lisensi milik GNC | Paling banyak pekerjaan; cakupan vendor dibangun bertahap |

**Dipilih: C** (keputusan builder; GNC menyerahkan pilihan teknis). A dan B
tidak bisa memenuhi tujuan multi-pelanggan dan perbaikan arsitektur sekaligus.

## 6. Arsitektur

```
 Browser (React, id/en) ──HTTPS/SSE──► gncnms server ──► PostgreSQL (inventaris, alert, pengguna)
                                          │   ▲
                                          │   └── alert engine, scheduler, notifier
                                          ▼
                                   collector (embedded di MVP) ──SNMP/ICMP──► perangkat
                                          │
                                          └──► VictoriaMetrics (metrik, label tenant)
```

- **Satu binary Go `gncnms`** dengan subcommand:
  - `server`: REST API, UI statis, scheduler polling, alert engine, notifier.
  - `migrate`: menjalankan migrasi database.
  - `collector` (roadmap): collector remote yang mengirim hasil ke server.
- Di MVP collector berjalan di dalam proses server, tetapi di balik antarmuka
  `Collector` yang sama dengan mode remote kelak.
- **PostgreSQL 16:** data relasional. Migrasi SQL di-embed ke binary.
- **VictoriaMetrics single-node:** metrik ditulis lewat
  `/api/v1/import/prometheus`, dibaca lewat `/api/v1/query_range`.

## 7. Model data inti

- `tenants(id, name, slug, created_at)`
- `users(id, email, name, password_hash, role, tenant_id NULL untuk staf GNC, locale)`
- `user_tenants(user_id, tenant_id)`: penugasan NOC ke tenant
- `snmp_credentials(id, tenant_id, name, version, community_enc, v3_*_enc)`:
  rahasia dienkripsi AES-256-GCM dengan kunci server
- `devices(id, tenant_id, hostname, ip, snmp_credential_id, parent_id, vendor,
  os, model, version, serial, sys_name, sys_descr, sys_object_id, location,
  status, status_reason, last_polled_at, last_poll_ms, uptime_s, disabled, tags)`
- `ports(id, tenant_id, device_id, if_index, name, alias, descr, type, speed_bps,
  admin_status, oper_status, mac, last_change_at)`
- `sensors(id, tenant_id, device_id, kind, index, descr, unit)`: kind =
  cpu, memory, temperature, voltage, sessions
- `alert_rules(id, tenant_id, name, kind, params jsonb, severity, for_seconds,
  scope jsonb, enabled)`
- `alerts(id, tenant_id, rule_id, device_id, port_id, state, severity, title,
  details, started_at, acked_by, acked_at, resolved_at, last_notified_at)`
- `notification_channels(id, tenant_id, kind, name, config_enc, enabled)`
- `events(id, tenant_id, device_id, kind, message, created_at)`: log kejadian
- `discovery_jobs(id, tenant_id, cidr, credential_ids, status, found, created_at)`
- `audit_log(id, user_id, tenant_id, action, target, created_at)`

## 8. Polling

- Scheduler mengantrekan setiap perangkat aktif tiap 60 detik ke worker pool
  (default 64 worker, bisa diatur). Timeout per perangkat 20 detik.
- **ICMP:** 3 ping per siklus → `gnc_icmp_rtt_ms`, `gnc_icmp_loss_ratio`.
- **SNMP inti (semua vendor):** sysUpTime, IF-MIB ifTable/ifXTable
  (ifHCIn/OutOctets, error, discard, status, kecepatan).
- **Driver vendor** (deteksi lewat prefix sysObjectID, lalu sysDescr):

| Vendor | Deteksi | CPU | Memori | Lainnya |
|---|---|---|---|---|
| Cisco IOS/IOS-XE/NX-OS | `.1.3.6.1.4.1.9.` + sysDescr | cpmCPUTotal5minRev `.1.3.6.1.4.1.9.9.109.1.1.1.1.8` | ciscoMemoryPoolUsed/Free `.1.3.6.1.4.1.9.9.48.1.1.1.5/.6` (byte) | Suhu ciscoEnvMonTemperatureStatusValue `.1.3.6.1.4.1.9.9.13.1.3.1.3` |
| MikroTik RouterOS | `.1.3.6.1.4.1.14988.1` | hrProcessorLoad `.1.3.6.1.2.1.25.3.3.1.2` | hrStorage RAM | Gauge `.1.3.6.1.4.1.14988.1.1.3.100.1.{2,3,4}` (unit 1 = °C, 3 = dV ÷10); fallback mtxrHlTemperature `.1.3.6.1.4.1.14988.1.1.3.10` (÷10) |
| Ruijie | `.1.3.6.1.4.1.4881.1.` | ruijieNodeCPUTotal5min `.1.3.6.1.4.1.4881.1.1.10.2.36.1.2.1.5` | ruijieMemoryPool Size/Used `.1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.6/.7` (KB) | Suhu `.1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.5` |
| FortiGate | `.1.3.6.1.4.1.12356.101.1`, `.12356.15` | fgSysCpuUsage `.1.3.6.1.4.1.12356.101.4.1.3` | fgSysMemUsage % `.1.3.6.1.4.1.12356.101.4.1.4`, kapasitas `.5` (KB) | Sesi fgSysSesCount `.1.3.6.1.4.1.12356.101.4.1.8` |
| Aruba ArubaOS/Instant | `.1.3.6.1.4.1.14823.` | sysExtProcessorLoad `.1.3.6.1.4.1.14823.2.2.1.2.1.13.1.3` | sysXMemory Size/Used `.1.3.6.1.4.1.14823.2.2.1.1.1.11.1.2/.3` (KB) | Suhu `.1.3.6.1.4.1.14823.2.2.1.2.1.10` |
| Aruba CX | `.1.3.6.1.4.1.47196.4.1.1.1` | HOST-RESOURCES | HOST-RESOURCES | Suhu `.1.3.6.1.4.1.47196.4.1.1.3.11.3.1.1.7` (÷1000) |
| Generik | lainnya | HOST-RESOURCES jika ada | hrStorage jika ada | — |

- Nama metrik: `gnc_if_in_octets_total`, `gnc_if_out_octets_total`,
  `gnc_if_in_errors_total`, `gnc_if_out_errors_total`, `gnc_if_oper_up`,
  `gnc_cpu_percent`, `gnc_mem_used_percent`, `gnc_temperature_celsius`,
  `gnc_voltage_volts`, `gnc_sessions`, `gnc_uptime_seconds`,
  `gnc_poll_duration_ms`. Label: `tenant`, `device`, plus `ifindex`/`sensor`.
- Laju trafik dihitung saat query (`rate()`), jadi counter wrap dan restart
  ditangani VictoriaMetrics.

## 9. Status perangkat dan anti-alert-palsu

- **UP** jika ICMP atau SNMP menjawab.
- **DOWN** hanya setelah gagal **3 siklus berturut-turut** (bisa diatur per
  tenant). Sebelum itu statusnya **WARNING (tidak stabil)**.
- **Reboot:** jika sysUpTime lebih kecil dari sebelumnya, catat event
  "perangkat reboot". Tidak dianggap down bila perangkat kembali dalam ambang
  konfirmasi.
- **Flapping:** lebih dari 4 perubahan status dalam 15 menit → status
  FLAPPING, satu notifikasi, notifikasi berikutnya ditahan sampai stabil 15 menit.
- **Dependensi:** jika induk (`parent_id`) DOWN, anak yang ikut tidak terjangkau
  diberi status **UNREACHABLE** dan tidak memicu notifikasi sendiri; alert
  induk menyebut jumlah anak yang terdampak.
- **Maintenance** (roadmap): jendela waktu yang menahan alert.

## 10. Alerting

- Jenis rule MVP: `device_down`, `port_down`, `cpu_high`, `mem_high`,
  `temp_high`, `if_util_high` (persen dari kecepatan port), `if_errors`,
  `icmp_loss`, `icmp_rtt_high`. Parameter: ambang, durasi "selama N detik",
  severity (info/warning/critical), cakupan (semua perangkat / tag / perangkat
  tertentu).
- Siklus alert: `firing` → `acknowledged` → `resolved`. Notifikasi saat firing
  dan saat pulih. Pengulangan notifikasi opsional (default mati).
- Kanal per tenant: **Telegram** (Bot API), **WhatsApp** (Meta Cloud API atau
  gateway HTTP generik dengan template URL/body, cocok untuk penyedia gateway
  lokal), **Email** (SMTP), **Webhook** (JSON).
- Template pesan Bahasa Indonesia, misalnya
  `🔴 DOWN: core-sw-01 (10.0.0.1) — PT Contoh — sejak 10:42 WIB`.
- Rule bawaan dibuat otomatis untuk tenant baru: perangkat down, port uplink
  down, CPU > 90% selama 5 menit.

## 11. API dan keamanan

- REST JSON di `/api/v1`. UI memakai cookie sesi httpOnly + SameSite=Lax;
  integrasi memakai token API (Bearer) per pengguna.
- Password bcrypt. Rahasia SNMP dan konfigurasi kanal dienkripsi AES-256-GCM.
- RBAC dicek di handler; isolasi tenant dicek di repository (setiap query
  menerima `Scope` berisi tenant yang boleh diakses).
- SSE `/api/v1/stream` mengirim perubahan status perangkat dan alert sesuai
  tenant pengguna.
- Audit log untuk perubahan konfigurasi.

## 12. Antarmuka

- React + TypeScript + Vite, i18n `id` (bawaan) dan `en`.
- Token tema GNC terpusat dalam satu file (warna, logo, nama produk), agar
  mudah diganti saat GNC memberi logo dan warna resmi.
- Halaman MVP: Login, Dashboard, Perangkat (daftar + filter), Detail Perangkat
  (ringkasan, port, grafik, sensor, event), Tambah/Discovery, Alert (aktif dan
  riwayat), Rule Alert, Kanal Notifikasi, Kredensial SNMP, Tenant dan Pengguna
  (platform admin), Profil.
- Grafik: uPlot (ringan, cepat untuk banyak titik), dengan zoom dan preset
  1 jam / 6 jam / 24 jam / 7 hari / 30 hari.
- Pemilih tenant di header untuk staf GNC.

## 13. Deploy

- `docker-compose.yml`: `gncnms`, `postgres:16`, `victoriametrics`.
- Konfigurasi lewat variabel lingkungan (`GNC_DATABASE_URL`, `GNC_VM_URL`,
  `GNC_SECRET_KEY`, `GNC_LISTEN`, dll.).
- Pengguna admin awal dibuat dari variabel lingkungan saat pertama kali jalan.

## 14. Pengujian

- Unit test Go: deteksi vendor, parser SNMP per vendor, logika status
  (konfirmasi, reboot, flapping, dependensi), evaluasi rule, enkripsi.
- Integrasi Go dengan PostgreSQL lokal: isolasi tenant di semua repository dan
  endpoint (akses lintas tenant = 404).
- Integrasi polling dengan simulator SNMP (snmpsim) memakai rekaman data
  untuk kelima vendor.
- Frontend: type check, build, dan smoke test Playwright dengan tangkapan layar.

## 15. Keputusan builder (bisa dikoreksi GNC)

- Nama kerja "GNC NMS", palet warna sementara (biru tua + aksen) sampai ada logo
  dan warna resmi GNC.
- Interval polling 60 detik; konfirmasi down 3 siklus; flapping 4 perubahan /
  15 menit.
- WhatsApp lewat dua jalur (Meta Cloud API dan gateway HTTP generik), karena
  penyedia gateway GNC belum diketahui.
- Lisensi: belum ditentukan; tidak ada file LICENSE sampai GNC memutuskan.

## 16. Pertanyaan terbuka untuk GNC

- Logo, warna resmi, dan nama produk.
- Penyedia WhatsApp yang dipakai GNC.
- Perkiraan jumlah perangkat per pelanggan dan total (untuk sizing).
- Lisensi produk.
