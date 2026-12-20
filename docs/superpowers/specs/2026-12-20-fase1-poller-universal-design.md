# GNC NMS Fase 1 — Poller SNMP universal dan Klien aktif — Dokumen Desain

- Tanggal: 2026-12-20
- Status: menunggu persetujuan GNC
- Roadmap: `docs/roadmap/2026-12-20-paritas-solarwinds.md`, Fase 1
- Padanan SolarWinds: Universal Device Poller, Device Studio, Hardware Health,
  pemantauan FortiGate/ASA, PoE, klien Wireless

## 1. Maksud dan alasan

Hari ini setiap sensor di GNC NMS ditulis sebagai kode per vendor
(`internal/vendor/*.go`) dan hanya mengenal lima jenis bacaan (CPU, memori, suhu,
tegangan, sesi). Menambah satu sensor berarti rilis baru.

Fase 1 punya dua tujuan:

1. **Tangkap apa pun dari SNMP.** Tim GNC bisa membaca OID apa pun (nilai tunggal
   atau tabel) dari form di UI, mengujinya ke perangkat sungguhan, memasangnya ke
   banyak perangkat, lalu melihat grafik dan menerima alert, tanpa rilis baru.
2. **Jawab pertanyaan NOC "siapa yang terhubung di router pelanggan X, dan sampai
   kapan"** tanpa login Winbox, termasuk riwayat "terakhir terlihat".

## 2. Keputusan GNC (dari diskusi 2026-12-20)

| Topik | Keputusan |
|---|---|
| Siapa membuat poller kustom dan menjalankan SNMP walk | Hanya tim GNC: `platform_admin` dan `noc`. Pelanggan hanya melihat hasil. |
| Klien aktif | Dengan riwayat "terakhir terlihat", disimpan 30 hari setelah klien terakhir terlihat. |
| Tampilan Klien aktif | Tab **Klien** di halaman perangkat dan halaman **Cari klien**, seperti sketsa di bagian 12, disetujui. |
| Cara membangun | Poller berupa **definisi data** yang dijalankan satu mesin umum (bagian 4, pilihan 1). |
| Akses login router | Diasumsikan GNC punya akun login ke sebagian router pelanggan; router tanpa akun tetap jalan dengan SNMP saja. |

## 3. Tujuan, non-tujuan, anti-tujuan

**Tujuan**

- Poller kustom: scalar dan tabel, tipe nilai, unit, peta enum, rumus, interval,
  aturan pemasangan, tombol Uji, aktif/nonaktif.
- SNMP walk dari halaman perangkat dan resolusi nama OID dari MIB yang diunggah.
- Paket vendor bawaan untuk MikroTik, FortiGate, Cisco; lalu Ruijie dan Aruba.
- Grafik poller di tab Grafik, tabel poller di tab baru, alert dari nilai poller.
- Klien aktif dari DHCP (RouterOS API), hotspot dan wireless/CAPsMAN (SNMP), dengan
  riwayat 30 hari, pencarian lintas router, dan alert pool DHCP hampir penuh.

**Non-tujuan (fase ini)**

- Memindahkan driver kesehatan yang sudah ada (CPU, memori, suhu, tegangan) ke
  paket data. Driver lama tetap jalan apa adanya.
- Pelanggan membuat poller sendiri (data model tetap menyiapkan kolom tenant).
- Poller berupa skrip, poller REST API umum (padanan Orion.APIPoller).
- Alert "MAC baru muncul", klien dari tabel ARP, watch list: Fase 3.
- SNMP trap dan syslog: Fase 2.
- SNMP set atau menjalankan skrip router lewat SNMP (`mtxrScriptRunOutput`).
- Riwayat nilai teks per baris tabel (yang disimpan hanya kondisi terakhir).

**Anti-tujuan (gagal walaupun "jalan")**

- Poller atau walk membebani router pelanggan sampai CPU-nya naik atau sesi lain
  macet.
- Satu poller tabel menciptakan deret waktu tak terbatas dan menjatuhkan
  VictoriaMetrics.
- Pelanggan melihat klien atau definisi poller milik pelanggan lain.
- Kredensial router keluar dari brankas terenkripsi.
- Data dipotong diam-diam: setiap pembatasan harus terlihat di UI.

## 4. Pendekatan yang dipertimbangkan

| Pilihan | Untung | Rugi | Keputusan |
|---|---|---|---|
| 1. Definisi data + satu mesin umum | Cocok dengan form dan tombol Uji; sensor baru tanpa rilis; batas mudah dipaksakan | Logika bercabang yang tidak biasa harus ditulis sebagai kode | **Dipilih GNC** |
| 2. Poller berupa skrip tertanam | Paling fleksibel | NOC harus menulis kode; butuh sandbox dan batas; tampilan tidak bisa otomatis | Ditolak; bisa ditambahkan kelak sebagai jalan keluar |
| 3. snmp_exporter di samping GNC NMS | Matang, banyak modul | Kredensial keluar dari brankas; tidak bisa menyimpan tabel teks dan riwayat klien; layanan tambahan | Ditolak |

Klien aktif tetap ditulis sebagai kode khusus karena menggabungkan tiga sumber dan
menyimpan waktu pertama/terakhir terlihat.

## 5. Tahap pengiriman

Satu dokumen desain, tiga tahap, masing-masing dengan rencana implementasinya
sendiri dan bisa dipakai setelah selesai:

| Tahap | Isi | Bagian |
|---|---|---|
| 1a | Definisi poller, mesin, form + Uji, SNMP walk, MIB, grafik/tabel, alert nilai poller | 6–8, 11, 12, 13 |
| 1b | Paket vendor MikroTik, FortiGate, Cisco; lalu Ruijie dan Aruba | 9 |
| 1c | Kredensial RouterOS API, kolektor Klien, tab Klien, Cari klien, alert pool DHCP | 10, 11 |

## 6. Definisi poller

### 6.1 Tabel `pollers`

| Kolom | Isi |
|---|---|
| `id` | BIGSERIAL |
| `tenant_id` | NULL = milik GNC, berlaku lintas pelanggan. Fase 1 selalu NULL. |
| `key` | slug unik, mis. `mikrotik.hotspot_active`; dipakai sebagai label metrik |
| `name` | nama tampilan (Bahasa Indonesia) |
| `kind` | `scalar` atau `table` |
| `definition` | JSONB, bagian 6.2 |
| `scope` | JSONB, bagian 6.4 |
| `interval_seconds` | ≥ 60; bawaan 300 untuk tabel, 60 untuk scalar |
| `enabled` | bool |
| `builtin` | true untuk poller dari paket vendor |
| `pack_version` | versi paket asal (poller bawaan) |
| `created_by`, `updated_by`, `created_at`, `updated_at` | audit |

Poller bawaan **tidak bisa diubah**. Tombol "Salin dan ubah" membuat poller baru
(`builtin=false`) dari isinya; poller bawaan bisa dinonaktifkan. Saat upgrade,
poller bawaan di-upsert berdasarkan `key` bila `pack_version` lebih baru, tanpa
menyentuh salinan buatan GNC dan tanpa mengubah `enabled` yang sudah diatur GNC.

### 6.2 Bentuk `definition`

```json
{
  "table": ".1.3.6.1.4.1.14988.1.1.5.1.1",
  "fields": [
    {"name": "user", "oid": ".2", "type": "text", "mib": "mtxrHotspotActiveUserName"},
    {"name": "ip",   "oid": ".3", "type": "ip"},
    {"name": "mac",  "oid": ".4", "type": "mac"},
    {"name": "sisa", "oid": ".8", "type": "seconds", "unit": "s"},
    {"name": "used", "oid": "...", "type": "gauge", "hidden": true},
    {"name": "size", "oid": "...", "type": "gauge", "hidden": true},
    {"name": "pakai", "formula": "used/size*100", "type": "gauge", "unit": "%"}
  ],
  "label": "user",
  "graph": ["pakai"],
  "count": true,
  "max_rows": 2000,
  "feeds_clients": "hotspot"
}
```

- `table`: OID entry tabel; tidak ada untuk scalar. Untuk tabel, `oid` di field
  relatif terhadap entry; untuk scalar, `oid` lengkap (berakhiran `.0`).
- `type`: `gauge`, `counter` (disimpan mentah, rate dihitung saat query seperti
  octet interface), `text`, `enum` (dengan `"enum": {"1": "sinkron", "0": "tidak sinkron"}`),
  `ip`, `mac` (OctetString → `aa:bb:cc:dd:ee:ff`), `timeticks` (→ detik), `seconds`.
- `mib`: nama objek, hanya untuk tampilan; poller tetap jalan tanpa file MIB.
- `label`: field yang menjadi nama baris (tabel).
- `graph`: field yang menjadi deret waktu. Field lain hanya masuk kondisi terakhir.
- `count`: simpan jumlah baris sebagai deret waktu.
- `max_rows`: batas baris per run, maksimal 5.000, bawaan 2.000.
- `feeds_clients`: `hotspot`, `wireless`, atau `capsman`; hasilnya diteruskan ke
  kolektor Klien (bagian 10).

### 6.3 Rumus

- Tata bahasa: angka, nama field, `+ - * /`, kurung, minus unary, fungsi `min(a,b)`,
  `max(a,b)`, `abs(a)`. Pengurai sendiri, tanpa `eval`, maksimal 200 karakter.
- Input hanya field bertipe `gauge` (field counter tidak boleh dipakai rumus).
- Input hilang atau pembagian nol → **tidak ada nilai** untuk sampel itu, bukan 0.
- Rumus diurai saat disimpan; kesalahan tampil di form di samping field-nya.

### 6.4 Pemasangan (`scope`)

```json
{"all": false, "vendors": ["MikroTik"], "models": ["CCR2004*"], "tags": ["hotspot"],
 "device_ids": [12, 40], "exclude_tenants": [7]}
```

Perangkat cocok bila memenuhi salah satu dari `vendors`, `models` (glob), `tags`,
atau `device_ids`, dan tenant-nya tidak ada di `exclude_tenants`. Scope kosong
berarti **tidak dipasang ke mana pun**; "semua perangkat" harus lewat `"all": true`
supaya tidak terpasang massal karena lupa mengisi.

Pemasangan lintas pelanggan (`all`, `vendors`, `models`, `tags`) hanya boleh diatur
`platform_admin`. NOC memasang poller hanya lewat `device_ids` di tenant yang
ditugaskan kepadanya, dan hanya bisa mengubah poller yang scope-nya seluruhnya
berada di tenant itu.

## 7. Mesin poller

### 7.1 Penjadwalan

- Poller kustom memakai kredensial SNMP dan port SNMP perangkat itu sendiri.
- Penjadwal terpisah dari poll kesehatan 60 detik yang sudah ada. Setiap pasangan
  (perangkat, poller) dijadwalkan sesuai `interval_seconds` dengan jitter acak
  ≤ 10% supaya tidak serentak.
- Worker pool sendiri: `GNC_CUSTOM_WORKERS`, bawaan 8.
- **Satu sesi SNMP poller kustom per perangkat pada satu waktu.** Run berikutnya
  untuk perangkat yang sama menunggu.
- Lewati perangkat yang SNMP-nya nonaktif atau berstatus down/tak terjangkau, agar
  timeout tidak menumpuk.
- Beberapa poller scalar dengan interval sama pada perangkat yang sama digabung
  dalam satu GET, maksimal 20 OID per PDU.
- Tabel diambil per kolom dengan BulkWalk (GetNext untuk SNMPv1), berhenti saat
  `max_rows` tercapai. Batas waktu satu run: 30 detik.
- Menonaktifkan atau menghapus poller menghapus `poller_rows` dan `poller_state`-nya;
  deret waktu lama di VictoriaMetrics hilang sesuai retensi.
- Daftar pemasangan di-cache dan dihitung ulang saat poller atau perangkat berubah
  (pola `Invalidate` seperti mesin alert).

### 7.2 Penyimpanan

| Data | Tempat | Bentuk |
|---|---|---|
| Field `graph` bertipe gauge | VictoriaMetrics | `gnc_poller_value{tenant,device,poller,field,row,label}` |
| Field `graph` bertipe counter | VictoriaMetrics | `gnc_poller_counter{…}` (query memakai rate) |
| Jumlah baris (`count`) | VictoriaMetrics | `gnc_poller_rows{tenant,device,poller}` |
| Kondisi terakhir semua field | PostgreSQL `poller_rows` | `(device_id, poller_id, idx)` → `data` JSONB, `updated_at`; baris yang hilang dihapus tiap run |
| Status run | PostgreSQL `poller_state` | `(device_id, poller_id)` → `last_run_at`, `last_ok_at`, `last_error`, `duration_ms`, `rows`, `limited` |

Label `row` berisi indeks SNMP; label `label` berisi nilai field label, dipotong
64 karakter. Scalar memakai `row="0"`.

### 7.3 Batas kardinalitas

- Per (perangkat, poller), paling banyak **200 baris** yang dijadikan deret waktu
  per field. Baris selebihnya tetap masuk kondisi terakhir dan hitungan baris.
- Per perangkat, paling banyak `GNC_POLLER_MAX_SERIES` deret (bawaan 2.000) dari
  semua poller kustom.
- Saat batas tercapai: `poller_state.limited = true`, event "Poller X dibatasi di
  perangkat Y" dicatat sekali, dan UI menampilkan tanda "dibatasi".

## 8. SNMP walk dan MIB

### 8.1 Walk

- `POST /api/v1/devices/{id}/snmp/walk` dengan `{oid, max_rows}`; `max_rows` ≤ 5.000,
  bawaan 1.000. Jawaban: `{rows: [{oid, name, type, value}], truncated, duration_ms}`.
- Hanya `platform_admin` dan `noc` (NOC hanya untuk tenant yang ditugaskan).
- Batas waktu 30 detik. Satu walk per perangkat pada satu waktu (409 bila sibuk);
  10 walk per menit per pengguna (429).
- Setiap walk dicatat di `audit_log` (`snmp.walk`, perangkat, OID).
- Dari hasil walk, tombol "Buat poller dari baris ini" membuka form poller dengan
  OID terisi.

### 8.2 Uji poller

- `POST /api/v1/pollers/test` dengan `{definition, device_id}` → nilai per field
  untuk maksimal 20 baris pertama, plus kesalahan per field. Batas dan audit sama
  dengan walk.

### 8.3 MIB

- Tabel `mibs (id, module UNIQUE, filename, source, uploaded_by, uploaded_at)`.
  Unggah hanya oleh `platform_admin`, maksimal 2 MB per file.
- Indeks nama↔OID dibangun saat start dan setelah unggah, dengan
  [gosmi](https://github.com/sleepinggenius2/gosmi) (MIT).
- Yang dibundel hanya MIB standar IETF (SNMPv2-SMI, SNMPv2-TC, SNMPv2-MIB, IF-MIB,
  ENTITY-MIB, ENTITY-SENSOR-MIB, HOST-RESOURCES-MIB, POWER-ETHERNET-MIB,
  BRIDGE-MIB, Q-BRIDGE-MIB, LLDP-MIB). MIB vendor tidak dibundel karena hak
  redistribusinya belum jelas; GNC mengunggahnya sendiri.
- Form poller menerima OID angka atau nama (bila MIB-nya ada); yang disimpan selalu
  angka.

## 9. Paket vendor (tahap 1b)

Paket disimpan sebagai file YAML di dalam biner (`internal/pollerpack/`), bentuknya
sama dengan bagian 6.2 ditambah `key`, `name`, `version`, `scope`, `interval`.
OID angka diisi builder dari MIB vendor; nama objek ikut sebagai `mib`.

**MikroTik** (MIKROTIK-MIB), scope `vendors: [MikroTik]` kecuali disebut lain:

| Key | Objek | Catatan |
|---|---|---|
| `mikrotik.dhcp_leases` | `mtxrDHCPLeaseCount` | scalar, grafik |
| `mikrotik.hotspot_active` | `mtxrHotspotActiveUsersTable`: Name, IP, MAC, ConnectTime, ValidTillTime, BytesIn/Out | hitung baris; tanpa grafik per baris; `feeds_clients: hotspot` |
| `mikrotik.wireless_clients` | `mtxrWlRtabTable`: Addr, Strength, TxRate, RxRate, SignalToNoise, Uptime, RadioName | hitung baris; `feeds_clients: wireless` |
| `mikrotik.capsman_clients` | `mtxrWlCMRtabTable`: Addr, RxStrength, TxRate, RxRate, Uptime, Ssid | hitung baris; `feeds_clients: capsman` |
| `mikrotik.optical` | `mtxrOpticalTable`: Name, RxPower, TxPower, Temperature | grafik per port SFP |
| `mikrotik.poe` | `mtxrPOETable`: Name, Status (enum), Power | grafik daya |
| `mikrotik.lte` | `mtxrLTEModemTable`: SignalRSSI, SignalRSRP, SignalRSRQ, SignalSINR, AccessTechnology | grafik sinyal |
| `mikrotik.ipsec_sa` | `mtxrIkeSATable`: State (enum) | tabel + alert |
| `mikrotik.simple_queues` | `mtxrQueueSimpleTable`: Name, BytesIn/Out, DroppedIn/Out | **nonaktif bawaan**, scope tag `queue-monitor`; ISP bisa punya ribuan queue |

**FortiGate** (FORTINET-FORTIGATE-MIB):

| Key | Objek |
|---|---|
| `fortigate.ha` | `fgHaSystemMode` (enum) dan tabel `fgHaStatsSyncStatus` + `fgHaStatsHostname` |
| `fortigate.vpn` | `fgVpnTunEntPhase2Name`, `fgVpnTunEntStatus` (enum), per tunnel |
| `fortigate.vdom` | `fgVdEntCpuUsage`, `fgVdEntMemUsage`, `fgVdEntSesCount` per VDOM |
| `fortigate.dhcp` | `fgDhcpLeaseUsage` per server DHCP |

**Cisco**:

| Key | Objek |
|---|---|
| `cisco.env` | CISCO-ENVMON-MIB: `ciscoEnvMonTemperatureStatusTable` (Descr, Value), `ciscoEnvMonFanStatusTable` dan `ciscoEnvMonSupplyStatusTable` (Descr, State enum) |
| `cisco.stack` | CISCO-STACKWISE-MIB: `cswSwitchState` (enum), `cswSwitchRole` |
| `standard.poe` | POWER-ETHERNET-MIB untuk vendor mana pun yang menjawab |

**Ruijie dan Aruba**: di akhir tahap 1b. Isinya ditentukan saat itu dari MIB
`ruijie/` dan `arubaos`/`arubaos-cx`, dengan desain singkat terpisah.

Setiap poller enum bawaan membawa alert bawaan yang **nonaktif** (mis. "Tunnel VPN
down", "HA tidak sinkron", "PSU gagal"), agar admin pelanggan tinggal
menyalakannya.

## 10. Klien aktif (tahap 1c)

### 10.1 Sumber

| Sumber | Cara | Isi |
|---|---|---|
| DHCP | RouterOS API: `/ip/dhcp-server/lease/print` | IP (`active-address`, cadangan `address`), MAC (`active-mac-address`, cadangan `mac-address`), nama (`host-name`, cadangan `comment`), `status`, `expires-after`, `last-seen`, `server` |
| Hotspot | poller `mikrotik.hotspot_active` | user, IP, MAC, sisa waktu |
| Wireless | poller `mikrotik.wireless_clients` | MAC, radio name, sinyal, rate, uptime |
| CAPsMAN | poller `mikrotik.capsman_clients` | MAC, SSID, sinyal, rate, uptime |

Router tanpa kredensial API tidak punya daftar DHCP, hanya jumlah lease dari SNMP.

### 10.2 Penyimpanan: tabel `clients`

| Kolom | Isi |
|---|---|
| `tenant_id`, `device_id` | pemilik |
| `source` | `dhcp`, `hotspot`, `wireless`, `capsman` |
| `mac` | huruf kecil, dipisah titik dua |
| `ip` | INET, boleh kosong |
| `name` | host-name, user hotspot, atau radio name |
| `detail` | JSONB: sinyal, rate, server, interface, status lease, byte |
| `expires_at` | waktu habis lease/sesi, boleh kosong |
| `first_seen`, `last_seen`, `connected` | riwayat |

Unik `(device_id, source, mac)`. Indeks `(tenant_id, mac)`, `(tenant_id, ip)`,
`(tenant_id, lower(name))`.

### 10.3 Aturan

- DHCP diambil **tiap 5 menit** untuk perangkat yang punya kredensial API. Hotspot
  dan wireless mengikuti run poller-nya (bawaan 5 menit).
- Setiap ambil yang **berhasil**: baris yang terlihat di-upsert (`connected = true`,
  `last_seen = now`), baris dari (perangkat, sumber) yang sama yang tidak terlihat
  diberi `connected = false`.
- Lease DHCP dihitung terhubung hanya bila `status = bound`.
- Ambil yang **gagal** tidak mengubah status klien; UI menampilkan "data terakhir:
  12.05" di atas tab Klien.
- Baris dihapus 30 hari setelah `last_seen` (tugas harian; `GNC_CLIENT_RETENTION`,
  bawaan `720h`).
- Pencarian `GET /api/v1/clients?q=&source=&connected=&device_id=`: pelanggan hanya
  di tenant-nya; NOC di tenant yang ditugaskan. Setiap pencarian oleh `noc` atau
  `platform_admin` dicatat di `audit_log` (`clients.search`, teks pencarian).
- Jumlah klien per sumber tersedia sebagai deret waktu (`gnc_poller_rows` dan
  `mtxrDHCPLeaseCount`) di tab Grafik.

### 10.4 Pool DHCP

- RouterOS API: `/ip/pool/print` (ukuran dari `ranges`) dan `/ip/pool/used/print`
  (jumlah terpakai per pool), tiap 5 menit bersama lease.
- Deret `gnc_dhcp_pool_used_percent{tenant,device,pool}`.
- Jenis alert baru `dhcp_pool_usage` (bagian 11).

## 11. Kredensial RouterOS API dan alert

### 11.1 Kredensial

- Tabel baru `api_credentials (id, tenant_id, name, kind, secret_enc, port, tls_mode, created_at)`.
  `kind = 'routeros'`; `secret_enc` berisi username dan password, dienkripsi dengan
  brankas yang sudah ada; `port` bawaan 8729; `tls_mode` = `tls_pinned` (bawaan)
  atau `plain`.
- `devices.api_credential_id` (FK, boleh kosong) dan `devices.api_cert_sha256`
  (sidik jari sertifikat yang dipin).
- **TLS:** layanan api-ssl tanpa sertifikat memakai cipher Diffie-Hellman anonim
  (dokumentasi MikroTik), dan TLS Go tidak mendukungnya. Karena itu router harus
  memasang sertifikat (self-signed boleh). Pada koneksi pertama yang berhasil, GNC
  menyimpan SHA-256 sertifikat router; koneksi berikutnya dengan sidik jari lain
  ditolak dengan pesan "Sertifikat router berubah". `platform_admin` dan
  `tenant_admin` bisa mereset pin.
- **Plain (8728)** mengirim password tanpa enkripsi (metode login sejak v6.43).
  Hanya bila `tls_mode = plain` dipilih secara sadar; form menampilkan peringatan
  "Hanya untuk jalur VPN".
- Library [go-routeros/routeros](https://github.com/go-routeros/routeros) (MIT),
  `DialTLSTimeout`, dengan `tls.Config` yang memverifikasi sidik jari.
- Pembungkus hanya mengekspos tiga perintah baca: lease DHCP, pool, pool terpakai.
  Tidak ada jalur untuk perintah lain.
- Panduan penyiapan router (ditampilkan di form kredensial; diuji di router v6 dan
  v7 sebelum dirilis):

```routeros
/certificate add name=gnc-api common-name=gnc-api days-valid=3650 key-size=2048
/certificate sign gnc-api
/ip service set api-ssl certificate=gnc-api address=<IP-server-GNC>/32 disabled=no
/user group add name=gnc-ro policy=read,api
/user add name=gnc-nms group=gnc-ro address=<IP-server-GNC>/32 password=<sandi-kuat>
```

### 11.2 Alert

| Jenis baru | Parameter | Subjek |
|---|---|---|
| `poller_value` | `poller` (key), `field`, `op` (`> < >= <= == !=`), `threshold` angka atau `value` teks (enum), `for_seconds` | per baris (tabel) atau per perangkat (scalar) |
| `dhcp_pool_usage` | `threshold` persen (bawaan 90), `for_seconds` | per pool |

- `tenant_admin` boleh membuat aturan ini untuk tenant-nya; daftar poller yang bisa
  dipilih hanya poller yang terpasang di perangkat tenant itu, ditampilkan dengan
  nama saja.
- Pesan alert memakai label baris, mis. "Tunnel VPN `ke-cabang-a`: down".
- Mesin alert mendapat jalur evaluasi baru untuk hasil poller kustom, terpisah dari
  `HandleOutcome` poll kesehatan.

## 12. Antarmuka

Mengikuti `DESIGN.md` (patch panel).

**Admin: Poller SNMP** (menu hanya untuk `platform_admin` dan `noc`)

```
Poller SNMP                                         [Poller baru]
Nama              Sumber                Dipasang ke            Status
Lease DHCP        mtxrDHCPLeaseCount    Semua MikroTik (412)   aktif, bawaan
Hotspot aktif     tabel, 6 kolom        Tag: hotspot (38)      aktif, bawaan
Uplink BGP        tabel, 3 kolom        3 perangkat            error di 1 perangkat
```

Form: nama, scalar/tabel, OID entry (angka atau nama MIB), field (nama, OID, tipe,
unit, enum, rumus, grafik ya/tidak, label), interval, batas baris, pemasangan,
**Uji di perangkat** (hasil tampil di bawah form), simpan. Poller bawaan: tombol
"Salin dan ubah" dan saklar aktif.

**Halaman perangkat**

- Tab **Grafik**: field `graph` muncul sebagai baris metrik baru, dikelompokkan per
  poller.
- Tab baru **Tabel**: kondisi terakhir poller tabel (SFP, tunnel VPN, queue, PoE),
  dengan tanda "dibatasi" bila kena batas.
- Tab baru **Klien**:

```
rb-kantor-01      Grafik  Port  Sensor  Tabel  Klien  Event

Cari MAC, IP, atau nama            [Semua 47] [DHCP 31] [Hotspot 12] [Wireless 4]
                                   [ ] tampilkan yang sudah putus
Status     Nama / user        IP           MAC                Sumber    Waktu habis       Terakhir terlihat
terhubung  laptop-keuangan    10.10.1.23   3c:22:fb:1a:..     DHCP      lease 6 j 12 m    baru saja
terhubung  user-hs-021        10.5.0.41    a4:83:e7:09:..     Hotspot   sisa 1 j 05 m     baru saja
putus      hp-tamu            10.10.1.88   5c:cf:7f:..        DHCP      habis 09.14       hari ini 09.10
```

- Tombol **SNMP walk** (hanya tim GNC): panel dengan input OID, tabel hasil, dan
  "Buat poller dari baris ini".

**Halaman lain**

- **Cari klien** di menu: kolom sama dengan tab Klien ditambah kolom Perangkat dan
  Pelanggan (untuk NOC).
- **Kredensial**: pilihan jenis SNMP atau RouterOS API, beserta panduan penyiapan.
- **Form perangkat**: pilih kredensial RouterOS API, status pin sertifikat, tombol
  reset pin.
- **Form aturan alert**: jenis "Nilai poller" dan "Pool DHCP penuh".

## 13. API dan izin

| Aksi | platform_admin | noc | tenant_admin | tenant_viewer |
|---|---|---|---|---|
| Lihat, buat, ubah, hapus poller | ya | ya, pemasangan terbatas (bagian 6.4) | tidak | tidak |
| Uji poller, SNMP walk | ya | tenant ditugaskan | tidak | tidak |
| Unggah MIB | ya | tidak | tidak | tidak |
| Lihat hasil poller, Tabel, Klien di perangkatnya | ya | tenant ditugaskan | tenant sendiri | tenant sendiri |
| Cari klien | semua | tenant ditugaskan | tenant sendiri | tenant sendiri |
| Kelola kredensial RouterOS API, reset pin | ya | tidak | tenant sendiri | tidak |
| Aturan alert `poller_value` / `dhcp_pool_usage` | ya | tidak | tenant sendiri | tidak |

Pelanggan menerima nama poller dan hasilnya, tidak pernah `definition` atau OID.

## 14. Keamanan dan data pribadi

- MAC, nama perangkat, dan user hotspot adalah data pribadi menurut UU PDP
  (UU 27/2022): retensi 30 hari, data dipisah per tenant, pencarian tim GNC diaudit.
- Kredensial RouterOS hanya didekripsi di proses poller saat dipakai, tidak pernah
  dikirim ke browser (form menampilkan "tersimpan").
- Walk, Uji, unggah MIB, perubahan poller, dan reset pin semuanya masuk `audit_log`.
- File MIB hanya diurai, tidak pernah dieksekusi; batas ukuran 2 MB.

## 15. Pengujian

- **Pengurai rumus**: tabel kasus (prioritas operator, kurung, minus unary, fungsi,
  pembagian nol, input hilang, input counter ditolak) dan fuzz test.
- **Mesin poller** dengan `snmpx.Fake`: scalar digabung ≤ 20 OID per PDU, tabel
  berhenti di `max_rows`, batas 200 baris grafik dan `GNC_POLLER_MAX_SERIES`
  menyalakan `limited`, timeout 30 detik, satu sesi per perangkat, perangkat down
  dilewati, enum dan mac terkonversi benar.
- **Scope**: kosong = tidak dipasang, `all`, glob model, `exclude_tenants`.
- **Paket vendor**: setiap YAML terurai, key unik, OID valid, scope valid; dijalankan
  terhadap fixture SNMP (rekaman walk perangkat sungguhan bila GNC menyediakan,
  selain itu fixture buatan dari MIB).
- **Klien**: upsert, putus, ambil gagal tidak memutus, `status != bound` tidak
  terhubung, purge 30 hari, isolasi tenant pada pencarian, audit pencarian NOC.
- **RouterOS API**: server palsu yang berbicara protokol sentence di atas TLS dengan
  sertifikat uji: pin pertama tersimpan, sidik jari beda ditolak, plain hanya bila
  dipilih, hanya tiga perintah yang bisa dipanggil.
- **API**: matriks izin bagian 13 (tenant_admin 403 untuk walk dan poller), batas
  laju walk (409 dan 429), pelanggan tidak menerima `definition`.
- **Smoke**: `make smoke` diperluas dengan satu poller scalar dan satu tabel
  terhadap simulator SNMP.

## 16. Keputusan builder (bisa dikoreksi GNC)

- Scope kosong = tidak dipasang; "semua" harus eksplisit.
- Pemasangan lintas pelanggan hanya oleh `platform_admin`; NOC hanya ke perangkat
  di tenant yang ditugaskan.
- Batas: walk 5.000 baris dan 30 detik; tabel 2.000 baris bawaan; 200 baris grafik
  per poller per perangkat; 2.000 deret per perangkat; interval minimal 60 detik.
- Nama metrik `gnc_poller_value`, `gnc_poller_counter`, `gnc_poller_rows`,
  `gnc_dhcp_pool_used_percent`.
- Pin sertifikat pada koneksi pertama (TOFU) untuk RouterOS API.
- Hanya MIB IETF yang dibundel.
- Simple queue MikroTik nonaktif bawaan.
- Alert bawaan untuk poller enum dibuat nonaktif.
- Retensi klien lewat konfigurasi server, bukan per tenant di UI.

## 17. Belum diketahui (diverifikasi saat build)

1. **Satuan `mtxrHotspotActiveUserValidTillTime`**: MIB-nya hanya `Integer32` tanpa
   deskripsi. Diduga detik tersisa dengan 0 = tanpa batas; wajib dicek di router
   v6 dan v7 sebelum kolom "sisa" ditampilkan.
2. **Klien wireless di RouterOS v7 paket `wifi`** (pengganti `wireless`): belum
   pasti tampil di `mtxrWlRtabTable`. Bila tidak, router itu hanya menampilkan DHCP
   dan hotspot di tab Klien; sumber API untuk tabel registrasi `wifi` dicatat
   sebagai pekerjaan lanjutan.
3. **Format indeks `mtxrWlRtabTable`** (MAC dan ifindex di dalam indeks): dicek dari
   walk sungguhan.
4. **Nama properti lease DHCP IPv4 di v6 dan v7**: dicek bahwa `active-address`,
   `active-mac-address`, `expires-after`, `status` ada di kedua versi.
5. **Panduan penyiapan router** (bagian 11.1): perintah diuji di v6 dan v7.

Rekaman `snmpwalk` dari beberapa perangkat GNC (MikroTik v6 dan v7 dengan hotspot
dan wireless, FortiGate, Cisco) akan mempercepat butir 1–3 dan menjadi fixture uji.
