# Desain singkat: paket poller Ruijie dan Aruba Instant

Tanggal: 2026-12-21. Lanjutan tahap 1b dari
`2026-12-20-fase1-poller-universal-design.md` (bagian 9: "Ruijie dan Aruba ...
dengan desain singkat terpisah").

## 1. Tujuan

Pelanggan GNC yang memakai switch Ruijie atau AP Aruba Instant mendapat data
selengkap pengguna MikroTik: tabel dan grafik di halaman perangkat, plus aturan
siap pakai (nonaktif bawaan) di halaman Aturan alert. Formatnya sama dengan
paket bawaan tahap 1b: file YAML di `internal/pollerpack/packs/`, disinkronkan
ke database saat start.

## 2. Cakupan

**Termasuk**
- Switch Ruijie (OS terdeteksi `rgos`).
- Aruba Instant (OS terdeteksi `aruba-instant`). Satu perangkat GNC adalah satu
  cluster, dipantau lewat IP virtual controller, sehingga tabel AP berisi semua
  AP di cluster itu.
- OS sebagai sasaran poller (bagian 4).

**Tidak termasuk**
- Controller ArubaOS (`arubaos`) dan switch AOS-CX (`arubaos-cx`). Sasaran OS
  membuat paket untuk keduanya mudah ditambahkan nanti.
- Ruijie wireless (Reyee/AC), karena belum ada MIB-nya.
- Tabel klien Aruba (`aiClientTable`). Tabel ini masuk tahap 1c "Klien aktif"
  lewat `feeds_clients`.
- Perubahan mesin poller selain sasaran OS.

**Jangan sampai terjadi (anti-goal)**
- Alert SFP berbunyi untuk port tanpa modul DDM. Ruijie mengirim RX `-10000`
  untuk nilai tidak valid, yang akan terbaca -100 dBm.
- Paket Instant berjalan di perangkat Aruba lain.

## 3. Pendekatan

| Cara | Isi | Untung / rugi |
|---|---|---|
| 1. Paket saja, sasaran vendor | `vendors: [aruba]`, `vendors: [ruijie]` | Paling cepat. Paket Instant ikut polling controller dan AOS-CX dengan hasil kosong, jadi ada permintaan SNMP sia-sia, dan kelak berlaku sebaliknya untuk paket CX. |
| **2. Paket + sasaran OS (dipilih)** | Sasaran poller diberi daftar `os` | Sasaran tepat dan siap untuk paket controller/CX. Biayanya satu tugas tambahan di mesin dan UI. |
| 3. Pola model | `models: ["5*"]` dan sejenisnya | Dibuang: model Instant hanya angka (515, 535) dan bisa bentrok dengan model lain. |

Pengguna memilih cara 2.

## 4. Sasaran OS

- `store.PollerScope` mendapat `OS []string` dengan tag JSON `os,omitempty`.
- `custompoll.Matches`: cocok bila salah satu nilai `os` sama dengan
  `device.OS`, tanpa membedakan huruf besar-kecil. Nilai ini di-OR dengan
  kolom sasaran lain, sama seperti vendor, model, dan tag, dan tetap tunduk
  pada `exclude_tenants`.
- `custompoll.CrossTenant`: `os` dihitung lintas tenant (hanya admin platform),
  sama seperti vendor dan model.
- Pemuat paket menerima kunci `os` (struct yang sama, jadi otomatis).
- Web:
  - Formulir poller mendapat kolom "OS" berupa daftar dipisah koma, seperti
    vendor, model, dan tag.
  - Payload menyimpan dan membawanya, supaya OS tidak hilang saat "Salin dan
    ubah" poller bawaan.
  - Ringkasan sasaran menampilkan "OS: …".
  - Kunci i18n baru ditambahkan di `id.ts` dan `en.ts`.
- Poller bawaan tetap tidak bisa diubah definisinya. Perbandingan "definisi
  berubah" di API ikut menghitung OS bila memang membandingkan sasaran.

## 5. Paket Ruijie (`ruijie.yaml`, sasaran `os: [rgos]`)

Semua OID di bawah `.1.3.6.1.4.1.4881.1.1.10.2`.

| Kunci | Tabel | Kolom | Interval | Grafik |
|---|---|---|---|---|
| `ruijie.optical` | `ruijieFiberTable` `.105.1.1.1`, indeks port | port `.2` (text, label); rx `.76`, tx `.81` (tersembunyi, satuan 0,01 dBm); rx_dbm, tx_dbm (rumus); temp `.17` (tersembunyi); temperature (rumus, °C); rx_status `.34` (enum) | 120 | rx_dbm, tx_dbm |
| `ruijie.fans` | `ruijieSystemFanStatusTable` `.1.1.43.1`, indeks perangkat.kipas.n | fan (indeks 1-3, text, label; unik per baris); status `.4` (enum); speed `.6` (RPM) | 300 | speed |
| `ruijie.power` | `ruijieSystemElectricalInformationTable` `.1.1.41.1`, indeks perangkat.psu | psu (indeks 1-2, text, label); status `.3` (enum) | 300 | – |
| `ruijie.temperature` | `ruijieSystemMultipleTemperatureTable` `.1.1.44.1` | name `.4` (label); current `.5` (°C); status `.8` (enum) | 300 | current |

**Rumus untuk nilai tidak valid.** Bahasa rumus tidak punya kondisi, tetapi
pembagian dengan nol menghasilkan "tidak ada nilai". Karena itu:

```
rx_dbm      = rx/100 + 0/(rx+10000)      # -10000 → tidak ada nilai
tx_dbm      = tx/100 + 0/(tx+10000)
temperature = temp_raw + 0/temp_raw      # 0 = DDM tidak didukung → tidak ada nilai
```

Beri komentar YAML di samping rumus ini.

**Enum**
- Kipas dan PSU (nilai MIB sama): 1 tidak terpasang, 2 gangguan, 3 siaga,
  4 normal, 5 gangguan, 6 tidak diketahui.
- rx_status: 1 tidak diketahui, 2 normal, 3 peringatan, 4 alarm.
- Suhu: 1 normal, 2 peringatan, 3 kritis, 4 gagal.

**Alert bawaan (semua nonaktif)**

| Kunci template | Nama | Kondisi | Severity |
|---|---|---|---|
| `ruijie.optical.weak` | Sinyal SFP Ruijie lemah | rx_dbm < -25 | warning |
| `ruijie.optical.rx_alarm` | Daya terima SFP alarm | rx_status == alarm | critical |
| `ruijie.fans.fault` | Kipas Ruijie gangguan | status == gangguan | critical |
| `ruijie.power.fault` | PSU Ruijie gangguan | status == gangguan | critical |
| `ruijie.temperature.hot` | Suhu Ruijie tidak normal | status != normal, selama 300 detik | warning |

## 6. Paket Aruba Instant (`aruba.yaml`, sasaran `os: [aruba-instant]`)

Semua OID di bawah AI-AP-MIB `.1.3.6.1.4.1.14823.2.3.3.1`.

| Kunci | Tabel | Kolom | Interval | Grafik |
|---|---|---|---|---|
| `aruba.instant_aps` | `aiAccessPointTable` `.2.1.1`, indeks MAC AP | mac (indeks 1-6, mac); name `.2` (label); ip `.3`; model `.6`; serial `.4`; cpu `.7` (%); mem_free `.8`, mem_total `.10` (tersembunyi, byte); memory (rumus `(mem_total-mem_free)/mem_total*100`, %); uptime `.9` (timeticks); status `.11` (enum); `count: true` | 120 | cpu, memory |
| `aruba.instant_radios` | `aiRadioTable` `.2.2.1`, indeks MAC AP + nomor radio | ap_mac (indeks 1-6, mac); radio (indeks 7, gauge); radio_mac `.3` (label); channel `.4` (text); noise_raw `.6` (tersembunyi); noise (rumus `-abs(noise_raw)`, dBm); utilization `.8` (rata-rata 64 detik, %); clients `.21`; status `.20` (enum); mode `.22` (text) | 300 | utilization, clients, noise |
| `aruba.instant_ssids` | `aiWlanSSIDTable` `.1.7.1`, indeks SSID | ssid `.2` (label); clients `.4`; status `.3` (enum) | 300 | clients |

**Enum**
- Status AP dan radio: 1 aktif, 2 mati.
- Status SSID: 0 aktif, 1 dimatikan.

`-abs(noise_raw)` membuat noise floor selalu negatif, apa pun tanda yang
dikirim firmware.

**Alert bawaan (semua nonaktif)**

| Kunci template | Nama | Kondisi | Severity |
|---|---|---|---|
| `aruba.instant_aps.down` | AP Instant mati | status == mati, selama 300 detik | critical |
| `aruba.instant_radios.down` | Radio Wi-Fi mati | status == mati, selama 300 detik | warning |
| `aruba.instant_radios.busy` | Radio Wi-Fi sibuk | utilization >= 80, selama 900 detik | warning |
| `aruba.instant_ssids.disabled` | SSID dimatikan | status == dimatikan | warning |

## 7. Simulator dan tes

**Data simulator**
- `testdata/snmprec/ruijie.snmprec`:
  - Dua port fiber: satu normal (sekitar -6 dBm), satu tanpa DDM (`-10000`,
    temp 0).
  - Dua kipas normal.
  - Dua PSU: satu normal, satu tidak terpasang.
  - Satu sensor suhu tambahan selain "Board" yang sudah ada.
- `testdata/snmprec/aruba.snmprec`:
  - Dua AP: satu aktif, satu mati.
  - Tiga radio.
  - Dua SSID.

**Tes**
- `Matches` dengan `os`: cocok tanpa membedakan huruf, tidak cocok untuk OS
  lain, dan `exclude_tenants` tetap menang.
- `CrossTenant` dengan `os`.
- Paket bawaan termuat: paket Instant cocok untuk perangkat `aruba-instant` dan
  tidak cocok untuk `arubaos-cx`. Paket Ruijie cocok untuk `rgos`.
- Tes integrasi simulator: semua poller Ruijie dan Aruba membaca baris. Port
  tanpa DDM tidak punya nilai rx_dbm dan temperature. Fungsi `community()`
  memetakan awalan `ruijie` dan `aruba` ke file simulatornya.
- Tes web: payload sasaran membawa OS bolak-balik, dan ringkasan menampilkan
  OS.
- Smoke UI: halaman `ruijie-dist-01` menampilkan tabel "Optik SFP Ruijie" dan
  halaman `aruba-ap-lobby` menampilkan tabel AP. Pakai pola tunggu dengan
  reload seperti tahap 1b.
- README dan roadmap: baris "menyusul" untuk Ruijie dan Aruba diganti menjadi
  sudah ada.

## 8. Batasan yang diketahui

- **AP yang keluar dari cluster.** Bila Instant langsung menghapus AP dari
  tabel (tidak menandainya "mati"), alert `aruba.instant_aps.down` tidak
  berbunyi. Alert berdasarkan jumlah baris belum ada di mesin. Perlu dicek di
  perangkat nyata, seperti bagian 17.1 spesifikasi fase 1.
- **Baris radio.** Baris radio diberi label MAC radio, bukan nama AP, karena
  mesin tidak menggabungkan dua tabel. MAC AP tetap tampil sebagai kolom.
- **Channel.** Channel radio ditampilkan apa adanya sebagai teks.

## 9. Keputusan saya (bisa dikoreksi)

- Nama kunci `ruijie.*` dan `aruba.instant_*`, dengan file paket `aruba.yaml`
  (kelak juga memuat `aruba.cx_*`).
- Trik rumus pembagian nol untuk nilai tidak valid. Pilihan ini dipakai untuk
  menghindari opsi field baru di mesin.
- `-abs()` untuk noise floor.
- Ambang -25 dBm (sama dengan MikroTik) dan utilisasi 80% selama 15 menit.
- Daya transmit radio dan daya PSU tidak dimasukkan, karena satuannya tidak
  pasti di MIB.

## 10. Diserahkan ke pembangun

Nama label i18n, urutan kolom, nilai persis baris simulator, dan isi tes web
dan smoke mengikuti pola tahap 1b.
