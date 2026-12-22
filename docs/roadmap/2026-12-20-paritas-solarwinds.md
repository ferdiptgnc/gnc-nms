# GNC NMS — Roadmap paritas fitur SolarWinds

- Tanggal: 2026-12-20
- Status: usulan, menunggu persetujuan urutan fase dari GNC
- Dasar: skema publik SolarWinds Information Service (SWIS) versi 2026.2 dari
  repositori [solarwinds/OrionSDK](https://github.com/solarwinds/OrionSDK)
  (lisensi Apache-2.0), diinventarisasi dengan REA.

## 1. Maksud

GNC ingin GNC NMS **selengkap dan sekuat SolarWinds** untuk monitoring jaringan,
tetapi tetap berciri GNC: multi-pelanggan sejak awal, Bahasa Indonesia, MikroTik
kelas satu, alert lewat WhatsApp dan Telegram, dan biaya operasional yang ringan.

Kita meniru **fitur**, bukan kode. Biner SolarWinds tidak dibongkar: lisensinya
(EULA) melarang reverse engineering, dan skema SDK publik sudah cukup memetakan
fiturnya.

## 2. Cara inventaris dibuat

| Langkah | Hasil |
|---|---|
| Skema SWIS 2026.2 (docs OrionSDK) | 2.069 entitas data |
| Entitas yang punya aksi (`/Invoke/<Entitas>/<Aksi>`) | 182 entitas, 937 aksi |
| REA `inspect_api_contract` atas swagger SWIS (diturunkan ke OpenAPI 3.0) | 1.322 operasi terdeklarasi, 0 tidak dikenal (evidence `ev_d8ca4666…`) |

Catatan: operasi API adalah **deklarasi**, bukan bukti perilaku saat berjalan.
Isi tiap modul di bawah diturunkan dari nama entitas dan aksinya.

## 3. Matriks paritas (modul jaringan)

Status GNC NMS hari ini: **Ada** = sudah jalan di MVP, **Sebagian** = ada dasarnya,
**Belum** = belum ada.

| Modul SolarWinds | Entitas | Isi utama (dari skema) | Sumber data | GNC NMS | Fase |
|---|---:|---|---|---|---|
| Orion core | 243 | Node, event, alert (ack, catatan, clear), grup dinamis, dependensi, maintenance, suppression, custom property, discovery, laporan, audit | SNMP, ICMP | Sebagian: node, event, alert, discovery, audit, multi-tenant | 1–2, 7 |
| NPM | 86 | Interface (bandwidth, persentil, forecast), Universal Device Poller (scalar & tabel), stack switch, multicast, real-time polling | SNMP | Sebagian: interface, CPU, memori, sensor dasar | 1, 4 |
| Device Studio + API Poller | 13 | Poller dari OID apa pun dengan template; poller REST API dengan template | SNMP, REST | Belum | 1 |
| Hardware Health | 33 | Sensor suhu, kipas, PSU, ambang per sensor | SNMP (ENTITY-SENSOR, MIB vendor) | Sebagian: suhu & tegangan MikroTik | 1 |
| Firewall / VPN / FortiGate / ASA / SD-WAN | 33 | Status HA, VDOM, tunnel VPN, sesi, SD-WAN | SNMP, API | Belum | 1 |
| PoE | 3 | Daya per port | SNMP (POWER-ETHERNET) | Belum | 1 |
| Log Analyzer (OLM) + trap | 21 | Syslog & trap, aturan pemrosesan, impor/ekspor aturan | Syslog, SNMP trap | Belum | 2 |
| UDT | 85 | Endpoint per port (MAC, IP, user), MAC baru/pindah/rogue, watch list, port tak terpakai, VLAN, VRF | SNMP (BRIDGE, Q-BRIDGE, ARP, LLDP/CDP) | Belum | 3 |
| Network Atlas / Maps | 11 | Peta topologi otomatis dan manual | LLDP, CDP, MNDP | Belum | 3 |
| Routing | 11 | Tetangga BGP/OSPF, route flap, VRF | SNMP (BGP4, OSPF) | Belum | 4 |
| Wireless (+ heatmap) | 25 | AP, klien, rogue AP, kekuatan sinyal | SNMP (MIB vendor) | Belum | 1 (klien), 4 |
| NTA (NetFlow) | 49 | Top talker, aplikasi, percakapan, AS, negara, CBQoS | NetFlow v5/v9, IPFIX, sFlow, MikroTik Traffic-Flow | Belum | 5 |
| NCM (+ Cirrus) | 129 | Backup & diff konfigurasi, cari konfigurasi, skrip ke banyak node, kepatuhan kebijakan, antrean persetujuan, firmware, EoL, kerentanan | SSH, Telnet, API | Belum | 6 |
| IPAM (DHCP/DNS) | 77 | Subnet, status IP, konflik, scope & lease DHCP, record DNS, reservasi IP | API DHCP/DNS, ICMP, ARP | Belum | 7 |
| IP SLA (VNQM) | 140 | Operasi IP SLA, jitter, MOS, VoIP | SNMP (CISCO-RTTMON), probe sendiri | Belum | 8 |
| NetPath | 12 | Jalur hop-by-hop dan latensi per hop | Probe dari poller | Belum | 8 |
| DPI / QoE | 14 | Waktu respons aplikasi | Paket (SPAN) | Belum | di luar cakupan awal |
| Engines, HA, EOC | — | Poller tambahan, high availability, banyak situs | — | Belum: satu poller pusat | 9 |

Di luar cakupan (bukan monitoring jaringan): APM/SAM, SRM, VIM, Cloud, DPA,
SEUM, SEM, ARM, SCM.

## 4. Kelebihan GNC yang dipertahankan

Hal-hal yang membuat GNC NMS **lebih baik** dari SolarWinds, bukan sekadar sama:

1. **Multi-pelanggan bawaan.** SolarWinds butuh Enterprise Operations Console
   terpisah untuk banyak situs/pelanggan; GNC NMS memisahkan tenant di setiap
   query sejak MVP.
2. **Tanpa Windows dan MS SQL Server.** Satu biner Go + PostgreSQL +
   VictoriaMetrics, jalan di Linux kecil.
3. **Tanpa lisensi per elemen.** Tidak ada hitungan node/interface/volume.
4. **MikroTik kelas satu.** Paket MIB MikroTik (klien hotspot, wireless, queue,
   SFP, LTE, DHCP) jadi bawaan, bukan poller buatan pengguna.
5. **Alert ke WhatsApp dan Telegram**, antarmuka Bahasa Indonesia.
6. **Rantai pasok yang bisa diaudit.** Belajar dari insiden SUNBURST (2020):
   build reproducible, dependensi dikunci, rilis bertanda tangan.

## 5. Fase dan langkah implementasi

Setiap fase menghasilkan fitur yang bisa dipakai sendiri. Ukuran: S (≤ 1 minggu),
M (2–3 minggu), L (4–6 minggu), untuk satu engineer.

### Fase 1 — Poller SNMP universal + paket vendor (L)

Padanan: Universal Device Poller, Device Studio, Hardware Health, FortiGate/ASA,
PoE, klien Wireless. Ini fondasi "tangkap apa pun dari SNMP".

1. **Mesin poller kustom.** Tabel `custom_pollers` (OID, scalar/tabel, tipe nilai
   gauge/counter/teks/enum, unit, peta enum, kolom label, interval) dan
   `custom_poller_assignments` (per perangkat, per vendor/model, atau per grup).
   Angka disimpan ke VictoriaMetrics (`gnc_custom{poller,device,index,label}`),
   teks/enum ke PostgreSQL.
2. **Transformasi aman.** Ekspresi sederhana atas satu atau beberapa OID
   (contoh `used/total*100`, rate dari counter) dengan parser sendiri, tanpa
   `eval`.
3. **SNMP walk & MIB browser.** `POST /devices/{id}/snmp/walk` dengan batas baris,
   batas laju, dan catatan audit; resolusi nama OID dari MIB yang diunggah admin.
4. **Uji sebelum simpan.** Tombol "Uji" menampilkan nilai dari perangkat terpilih.
5. **Tampil & alert.** Poller muncul di tab Grafik (komponen Metrics) dan tabel di
   tab baru; rule alert bisa memakai poller kustom sebagai sumber metrik.
6. **Paket vendor bawaan** (template data, bukan kode):
   - MikroTik: jumlah lease DHCP, pengguna hotspot aktif (user, IP, MAC, sisa
     waktu), klien wireless & CAPsMAN (sinyal, rate, uptime), simple queue
     (byte, drop), SFP DDM, PoE, LTE (RSRP/RSRQ/SINR), IPsec SA.
   - FortiGate: mode & sinkron HA, tunnel VPN, jumlah sesi, pemakaian lease DHCP,
     CPU/memori per VDOM.
   - Cisco: sensor lingkungan (CISCO-ENVMON), stack (CISCO-STACKWISE), PoE.
   - Ruijie (optik SFP, kipas, PSU, suhu) dan Aruba Instant (AP, radio, SSID) sudah ada; controller ArubaOS dan switch AOS-CX menyusul.
7. **Halaman "Klien aktif"** per perangkat: gabungan klien hotspot, wireless, dan
   DHCP.
8. **Detail lease DHCP dengan waktu habis** lewat RouterOS REST API (jenis
   kredensial baru `routeros_api`, hanya baca). Jalur SNMP `mtxrScriptRunOutput`
   tidak dipakai secara bawaan karena butuh community tulis.

Selesai bila: admin membuat poller dari OID, mengujinya, memasangnya ke banyak
perangkat, melihat grafiknya, dan menerima alert; MikroTik menampilkan klien
hotspot, wireless, dan DHCP beserta waktu habisnya.

Status tahap 1c (Klien aktif): **sudah dibangun** (2026-12-22). Isinya tab Klien
di halaman perangkat, halaman Cari klien, dan alert "Pool DHCP penuh", untuk
butir 7 dan 8. Butir 8 memakai RouterOS API biner (kredensial jenis `routeros`),
bukan REST, agar router v6 ikut terlayani. Waktu habis baru tampil untuk lease
DHCP; sisa waktu hotspot disembunyikan sampai satuannya dipastikan. Daftar cek
di router asli (README) belum dijalankan.

### Fase 2 — Pusat event & alert (M)

Padanan: Log Analyzer, trap, AlertActive, AlertSuppression, MaintenancePlan,
Dependencies.

1. Penerima SNMP trap (v1/v2c/v3) dan syslog (UDP/TCP, RFC 3164/5424), dipetakan
   ke perangkat dan tenant.
2. Aturan pemrosesan (cocokkan pola, ubah severity, abaikan, buat alert).
3. Alert: acknowledge, catatan, eskalasi bertingkat (NOC → engineer → manajer).
4. Jendela maintenance terjadwal per perangkat/grup/tenant.
5. Dependensi induk-anak: perangkat di belakang uplink yang mati tidak membanjiri
   alert.

### Fase 3 — Topologi & pelacakan endpoint (L)

Padanan: UDT, Network Atlas, Switch Port Mapper.

1. Kumpulkan LLDP, CDP, MNDP (MikroTik), FDB (BRIDGE/Q-BRIDGE), ARP, VLAN.
2. Port → MAC → IP → hostname; riwayat perpindahan.
3. Alert MAC baru, MAC pindah, dan MAC di watch list.
4. Laporan port tak terpakai dan kapasitas port switch.
5. Peta topologi otomatis per tenant, dengan status link langsung dari poller.

### Fase 4 — Kedalaman NPM (M)

1. Persentil ke-95 per interface (untuk tagihan ISP) dan laporan bulanan.
2. Forecast kapasitas (kapan link penuh).
3. Tetangga BGP/OSPF dan deteksi route flap (BGP4-MIB, OSPF-MIB, MIB MikroTik).
4. Grup dinamis dan custom property untuk perangkat/interface.
5. Polling real-time interface (tiap 1–5 detik) saat troubleshooting.
6. Halaman korelasi metrik (gaya PerfStack): tarik beberapa metrik ke satu sumbu
   waktu.

### Fase 5 — Analisis trafik flow (L)

Padanan: NTA.

1. Kolektor NetFlow v5/v9, IPFIX, sFlow, MikroTik Traffic-Flow.
2. Penyimpanan flow terpisah dari metrik (pilihan teknologi diputuskan saat desain
   fase ini).
3. Top talker, aplikasi/port, percakapan, AS, negara; per interface dan per tenant.
4. Alert lonjakan trafik.

### Fase 6 — Manajemen konfigurasi (L)

Padanan: NCM.

1. Backup terjadwal lewat SSH/API: RouterOS `/export`, Cisco `show running-config`,
   FortiOS `show full-configuration`, Ruijie, ArubaOS.
2. Diff antar versi; backup otomatis saat syslog melapor perubahan konfigurasi.
3. Kepatuhan kebijakan (aturan pola) dengan laporan per tenant.
4. Skrip ke banyak perangkat dengan antrean persetujuan dan catatan audit.
5. Inventaris firmware dan EoL.

### Fase 7 — IPAM & DHCP/DNS (M)

1. Subnet dan status IP (dari ping, ARP fase 3, dan lease DHCP).
2. Deteksi konflik IP.
3. Utilisasi scope DHCP: MikroTik (REST), FortiGate, Windows DHCP, ISC Kea.
4. Reservasi IP lewat API.

### Fase 8 — Pengukuran sintetis & jalur (M)

Padanan: IP SLA (VNQM), NetPath.

1. Baca operasi IP SLA Cisco (CISCO-RTTMON-MIB) dan Netwatch MikroTik.
2. Probe sendiri dari poller: ICMP jitter/MOS, HTTP, DNS, TCP.
3. Jalur hop-by-hop dengan latensi per hop.

### Fase 9 — Skala, jangkauan & laporan (L)

Padanan: Additional Polling Engines, HA, EOC, Reports.

1. Poller jarak jauh (kolektor di jaringan pelanggan, koneksi keluar ke pusat).
2. High availability untuk server pusat.
3. Laporan terjadwal (PDF/Excel) dan laporan SLA per tenant.

Catatan: bila banyak pelanggan GNC berada di balik NAT atau IP privat, langkah 1
fase ini sebaiknya ditarik ke depan, setelah Fase 1.

## 6. Urutan yang diusulkan

1 → 2 → 3 → 4 → 6 → 5 → 7 → 8 → 9.

- Fase 1 dulu: menjawab langsung kebutuhan "tangkap apa pun dari SNMP" dan fitur
  klien DHCP/hotspot MikroTik, serta jadi fondasi fase lain.
- Fase 2 berikutnya: kebutuhan harian NOC (trap, syslog, maintenance, dependensi).
- NCM (6) sebelum NetFlow (5): backup konfigurasi pelanggan lebih sering
  dibutuhkan MSP dan butuh infrastruktur lebih ringan.

Setiap fase melewati desain → rencana → implementasi (TDD) sebelum fase berikutnya.
