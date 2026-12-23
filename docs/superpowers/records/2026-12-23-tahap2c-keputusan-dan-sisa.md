# Tahap 2c — keputusan eksekusi dan sisa pekerjaan

Catatan ini menyimpan semua keputusan (ruling) yang diambil selama eksekusi rencana
`docs/superpowers/plans/2026-12-23-tahap2c-prediksi-kapasitas.md`, dan semua temuan kecil yang
sengaja ditunda. Baris di bawah disalin apa adanya dari buku catatan eksekusi (bahasa Inggris).
Setiap keputusan menyebut alasannya dan biayanya bila keliru, supaya mudah dibatalkan.

Rentang commit: `eef7878..e5664e5` di cabang `tahap2-tampilan-advance`.
Tinjauan akhir seluruh cabang: siap digabung setelah perbaikan (0 kritis, 3 temuan penting, 2 temuan
kecil dinaikkan karena berdampak pada pengguna). Perbaikan sudah masuk (`95f0da2`, `fb6fa0d`,
`54112f2`, `727dab2`, `b8f238d`, `e5664e5`) dan tinjauan ulang menyatakan semua temuan selesai.
Kelima butir Review Focus rencana dinyatakan terpenuhi.

Dua hal yang mempersempit atau menunda spesifikasi §11 dan perlu diketahui GNC:
- R32/R39 menambah syarat "masih naik": tren 10 hari terakhir minimal seperempat tren 30 hari.
  Ini mencegah alarm palsu setelah lonjakan sekali, tetapi dataran baru 7–9 hari masih bisa
  tampil sebagai prediksi.
- R33: pola musiman mingguan (link kantor yang turun dalam tiap akhir pekan) belum ditangani;
  usulan lanjutan: hitung tren dari maksimum 7 hari bergulir.

## Keputusan yang diambil (urut waktu)

- Ruling: R1 — Fit gains `Len int` (array length incl. NaN slots); x = array index 0..Len-1 as the plan says; Intercept is the value at index 0; Crossing uses fitted(Len-1) = Intercept + Slope*(Len-1); Current = last non-NaN value — cost if wrong: one extra field.
- Ruling: R2 — Crossing returns true only if Slope > 0, R2 ≥ 0.3, fitted(Len-1) < threshold AND Current < threshold, and the crossing day ≤ 90 days after today; crossing day = today + ceil((threshold − fitted(Len-1)) / Slope) days, as the local midnight in today's Location (spec §11: items already above are handled by alerts; Review Focus 5: crosses_at never in the past) — cost if wrong: a series whose fit is still below but whose last actual value is above stays hidden (the alert covers it).
- Ruling: R3 — the forecast table goes in migration 0012_capacity_forecasts.sql — cost if wrong: none.
- Ruling: R4 — 30 points = 29 complete local days D−29..D−1 plus today's partial: one query_range with start = local midnight of D−28, end = local midnight of today, step 86400 s, expression window [1d] (each value = max of the preceding day), plus the same expression with window = seconds since local midnight evaluated at now (skip today when under 5 minutes old). Use VM's nocache=1 like the existing queryRange so VM does not align start to UTC step multiples. Zones with DST shift by an hour around transitions — accepted — cost if wrong: one hour of a day attributed to its neighbour in DST zones.
- Ruling: R5 — per port, the threshold is the lowest enabled if_util_high rule that applies to the device AND whose Params.Ports is empty or contains this ifindex (the engine's own wantPort rule); else 80. Memory: lowest applicable mem_high (alerting.Thresholds) else 90. Pool: 100 — cost if wrong: a port-only rule now shapes its own port's forecast, which is what "berlaku" means.
- Ruling: R6 — a run visits every tenant (Tenants.List with an all-tenants scope) and calls Replace for each, with an empty set when nothing qualifies; only active (enabled) devices yield items; series whose device label is not an active device of that tenant are skipped — cost if wrong: one Replace per tenant per hour.
- Ruling: R7 — the table keeps the spec's columns; points JSONB is an array of Len numbers with null for missing days; the API recomputes `intercept` per item with forecast.LinearFit(points) and returns it with the plan's fields — cost if wrong: a few microseconds per item on read.
- Ruling: R8 — GET /forecasts returns {"timezone": "<GNC_TIMEZONE>", "items": [...]}, and the web counts days and formats dates in that zone; forecastHeadline/… take the timezone as an extra argument — cost if wrong: an extra wrapper object on a new endpoint.
- Ruling: R9 — the Job serialises runs (one at a time) and exposes Kick(): a non-blocking send on a 1-buffered channel that Run consumes, so a run-now during a run queues exactly one more pass; Server.RunForecast = func(ctx) error { job.Kick(); return nil }; POST returns 202 after Kick — cost if wrong: a caller wanting fresh results must poll GET.
- Ruling: R10 — label: port = "<name> (<alias>)" when alias is non-empty and differs from name, else name, else "ifindex:<n>" when the port row is gone; pool = pool name; memory = "" (the UI shows "Memori <hostname>") — cost if wrong: copy only.
- Ruling: R11 — the Ringkasan panel follows advance-ringkasan.png minus "Aman" rows: header "Prediksi kapasitas" + muted "tren 30 hari"; each row: spark (left), title ("Pool DHCP <pool>", "Port <label>", "Memori <hostname>"), second line (hostname + ", " + rate, or just the rate for memory), headline right (down colour within 14 days, warning colour later) — cost if wrong: visual only.
- Ruling: R12 — dev-metrics.py must leave the live demo series intact and produce a clean demo: synthetic samples end before each series' earliest live sample (like 2b R22), counters use ≤ 5-minute spacing so rate()[5m] has data, and the junction with live counters must not read as a reset spike (check with VM export; pick a continuous or non-overlapping design); acceptance = the pool, port and memory demo items appear and the smoke passes on a fresh dev stack — cost if wrong: dev data only.
- Task 1: Ruling: R13 — the crossing day uses ceil with a 1e-9 tolerance (math.Ceil(x - 1e-9)) so a line that reaches the threshold exactly on a day boundary is not pushed one day late by float error (implementer concern: 65/150 exact lines off by one; at exactly 90 days the item would vanish); a test pins an exact-boundary case including day 90 — cost if wrong: a line that crosses a hair (<1e-9 day) after midnight is reported one day early.
- Task 1: Ruling: R14 — the crossing day is at least 1 (N = max(1, ceil(x − 1e-9))) so crosses_at is never today's midnight, which is already past (Review Focus 5) — cost if wrong: none.
- Ruling: R15 — LinearFit treats ±Inf like NaN (missing); Task 2, the first caller, adds it to fit.go with a test — cost if wrong: none.
- Ruling: R16 (amends R4) — today's partial maximum enters slot 29 only when it is ≥ the last complete non-NaN day's value; otherwise slot 29 is NaN (array stays 30 slots, Crossing still counts from today, Current = the last complete day's peak) — why: spec §11 says daily maxima; a partial day is only a valid daily maximum once it has already reached yesterday's level — cost if wrong: a series whose today has already set a lower-than-yesterday max loses today's point until the next run after it rises (no flicker either way).
- Ruling: pass GNC_FORECAST_INTERVAL through deploy/docker-compose.yml (default 1h) and list it in deploy/.env.example and the install.sh-written .env, beside GNC_POLL_INTERVAL — spec makes it a deploy setting and the README documents it, so a Compose install (the supported install path) must be able to set it — cost if wrong: one unused env line.
- Ruling: smoke always requires "Pool DHCP pool-tamu" in the capacity table; it requires the port and memory items too only while the demo history is fresh (the gnc_dev_history{kind="forecast"} marker is under 12 h old, read from VictoriaMetrics); otherwise it prints one line saying the demo history has aged and to delete .dev/vm, and passes — keeps R12's fresh-stack acceptance automatic without breaking smoke on an older stack — cost if wrong: an older stack's port/memory regression goes unnoticed by smoke.
- Final: Ruling: R30 — I-1 fixed in full: migration 0013 forecast_runs (per-tenant ok_at/failed_at/error), GET /forecasts adds computed_at (oldest ok_at in scope, null if any in-scope tenant never succeeded) and stale (ok_at older than 3× GNC_FORECAST_INTERVAL, or a failure newer than ok_at); the UI shows when it was computed, warns when stale, never shows the all-clear sentence when computed_at is null or stale; the job gets its own VM client with a 120 s timeout — a NOC engineer must be able to tell fresh from stale and "nothing will cross" from "nothing computed" — cost if wrong: one table and a header line.
- Final: Ruling: R31 — headline for a crossing day that is today reads "Penuh hari ini"/"80% hari ini"; a crossing day already past reads "Penuh pada 8 Jan (terlewati)"/"80% pada 8 Jan (terlewati)"; the Math.max(1, days) clamp goes; English uses singular "day" for 1 (M-5 folded in) — honest text for rows the job has not refreshed — cost if wrong: copy only.
- Final: Ruling: R32 — I-2: an item also needs the OLS slope over the last 10 slots (at least 5 valid points) to be at least 25% of the full-window slope; this narrows spec §11's rule (OLS, slope > 0, R² ≥ 0.3) and is recorded as such — a pool/link/memory that jumped once and then stayed flat is routine and must not read "Penuh ±6 hari" — cost if wrong: a real rise that paused in its last 10 days is hidden until it resumes.
- Final: Ruling: R33 — I-3 (weekly seasonality) is not fixed in 2c; the series stays spec §11's daily maximum; flagged for GNC as a follow-up (fit on a trailing 7-day max) — changing the series is a spec change with its own trade-offs — cost if wrong: office links with deep weekend dips stay unforecast until then.
- Final: Ruling: R34 — M-1 re-graded Important by effect: an item needs a valid point in slots 26–29, so a deleted pool or unreachable device stops producing an extrapolated item within ~3 days — a vanished pool showing "Penuh ±N hari" for weeks is a false alarm — cost if wrong: a device down 3+ days loses its forecast until it returns.
- Final: Ruling: R35 — M-2 re-graded Important by effect: port percentages above 105% are gaps before the fit — one counter glitch otherwise blocks a port's forecast for 30 days (missed crossing) — cost if wrong: a real >105% sample (speed misreported) is ignored.
- Final: Ruling: R36 — M-6 folded into the README update the fix wave makes anyway (exclusions: down ports, unknown speed, disabled devices; pools always 100%; plus R30–R35 behaviour).
- Final: Ruling: declined-to-judge — pool threshold fixed at 100% even when the tenant's dhcp_pool_usage rule is lower — spec §11 prescribes "Penuh" at 100%, the alert covers the lower level — cost if wrong: the forecast date is later than the alert.
- Final: Ruling: declined-to-judge — forecast uses 5-minute rate peaks while if_util_high fires on per-poll rates — plan prescribes rate[5m]; the gap is small next to a 30-day trend — cost if wrong: an alert can fire a little before the predicted day.
- Final: Ruling: declined-to-judge — logical interfaces (VLAN, tunnel, bond) with speed > 0 are forecast — spec §11 says "port up berkecepatan > 0"; a logical link near its speed is still worth seeing — cost if wrong: extra rows.
- Final: Ruling: declined-to-judge — "Sekarang" shows the last daily peak, not the live value — it is the value the fit used (R1/R16) — cost if wrong: a reader compares it with a live graph and sees a different number.
- Final: Ruling: declined-to-judge — DST beyond the ledger minors — R4 accepted it; Indonesian zones have no DST — cost if wrong: a one-day shift once a year in DST zones.
- Final: Ruling: declined-to-judge — the spark's x-axis runs to the crossing day and squeezes far crossings — plan geometry, visual only — cost if wrong: a cramped spark.
- Final: Ruling: declined-to-judge — panel sits under "Perlu tindakan", not on the availability row as in the mockup — follows spec §8 — cost if wrong: layout only.
- Final: Ruling: declined-to-judge — "Hitung ulang" is platform_admin only — plan decision — cost if wrong: noc must wait for the hourly run.
- Final: Ruling: declined-to-judge — dev-metrics demo ageing and smoke freshness — dev only, ruled in Task 5 — cost if wrong: none for users.
- Final: Ruling: R37 (amends R32) — the recent-slope test runs over the last 10 slots and also the last 7 slots (each when ≥ 5 valid points), each needing ≥ 25% of the full slope — the 10-slot test alone let a 7-day plateau through — cost if wrong: a real trend that dipped during the last week is hidden until it resumes; a jump followed by ≤ 6 flat days still gives an item.
- Final: Ruling: R38 — one never-computed tenant makes an all-customer view read "Prediksi belum dihitung." (including ~2 min after an upgrade) — as R30 ruled: honest beats a partial all-clear — cost if wrong: a brief notice after each fresh install or new tenant.
- Final: Ruling: R39 (supersedes R37) — remove the 7-slot test; keep R32's 10-slot test (≥ 5 points, ≥ 25% of the full slope), which the re-reviewer found passes every weekend-dip case — a recurring twice-weekly false all-clear on real trends is worse than R32's known cost (a 7–9-day plateau can still read as rising until the 10-slot window is all plateau) — cost if wrong: a failover or new-customer plateau shows a forecast for up to ~3 days. Applied as a one-condition revert of the wave's own deviation, beyond the single-wave rule, because the residual came from the wave itself; a scoped check follows.

## Catatan peninjau (⚠️)

- Task 1: review Approved (0 Critical, 0 Important); ⚠️ for Task 2: the caller must always pass all 30 slots (NaN for a missing/skipped today) or every date shifts a day.

## Temuan kecil yang ditunda

- Task 1: minor (deferred): in zones whose DST skips midnight (America/Havana, Santiago) Crossing can return 23:00 of the previous day, i.e. a date one day early (R4 accepts hour shifts; Indonesian zones have no DST).
- Task 1: minor (deferred): TestSpikeDay's Crossing assertion is also rejected by the 90-day limit, so it does not isolate R² (the separate R2 assertion does).
- Task 2: DONE_WITH_CONCERNS (2189a7f R15 Inf, 986e69a job) — concerns: DST spring-forward drops yesterday's point for up to 28 days in DST zones (observation, R4 accepted DST effects; Jakarta unaffected) → minor (deferred); the VM client's 15 s timeout may be tight for a large tenant's 29-day port query (observation, sent to the reviewer).
- Task 2: minor (deferred): in DST zones a spring-forward day drops yesterday's point from the 30 for up to 28 days.
- Task 2: minor (deferred): the 15 s VictoriaMetrics client timeout (and VM's default -search.maxQueryDuration 30 s) may fail a very large tenant's 29-day port subquery on every run, keeping its rows stale with only a warn log; not measured.
- Task 2: minor (deferred): DST spring-forward — end = start + 28 days would keep yesterday's slot (current end = today's midnight yields 28 steps).
- Task 2: minor (deferred): each tenant failure is logged twice (job.go:116 and as part of the joined error at :77).
- Task 2: minor (deferred): a device deleted during a run fails that tenant's Replace on the FK; the next run recovers.
- Task 2: minor (deferred): Job.tenant() is ~105 lines; the port section could be its own function.
- Task 2: minor (deferred): run serialisation (R9) has no test.
- Task 2: minor (deferred): with no non-NaN complete day, dropLowToday keeps today's value (literal R16 says NaN); harmless since LinearFit needs ≥ 7 points.
- Task 2: minor (deferred): the "equal" case in TestJobTodayCountsOnceItReachesTheLastPeak relies on exact float equality after the bytes→% conversion.
- Task 3: minor (deferred): scope tests lack noc with ?tenant=<unassigned> and admin narrowing with ?tenant=<A>.
- Task 3: minor (deferred): API tests insert rows in crosses_at order, so ordering by id alone would also pass.
- Task 3: minor (deferred): a port row with an empty name but an alias is labelled ifindex:<n> (alias dropped); the comment says "port row is gone" for that branch too.
- Task 4: minor (deferred): the Ringkasan forecast panel is cramped in the 2a right column (header link wraps; titles break mid-name at 1280 px); the "Laporan kapasitas" link is an extra not in R11/mockup but is the panel's only route to the report.
- Task 4: minor (deferred): the printed capacity tab names no customer or filter (the availability report does).
- Task 4: minor (deferred): the kind filter is not kept in the URL (only ?tenant=).
- Task 4: minor (deferred): the top-bar takeover effect is copied from the availability report (Capacity.tsx:45-51 vs Reports.tsx:71-77).
- Task 4: minor (deferred): a very slow rise can read "naik 0% per minggu".
- Task 4: minor (deferred): the "±1 hari" clamp also hides a crossing days in the past when the forecast job keeps failing (computed_at unused).
- Task 4: minor (deferred): English reads "in ±1 days".
- Task 4: minor (deferred): nothing tests that Capacity.tsx sends limit or renders the capped note (helper-only test); the RED evidence for the fix is a prose summary.
- Task 5: minor (deferred): a partial VictoriaMetrics write leaves no marker; the next run treats the oldest synthetic sample as live and writes little (dev-metrics.py:454-455).
- Task 5: minor (deferred): dev-metrics.py:386 recomputes midnight.date() the long way.
- Task 5: minor (deferred): an over-long header comment line in ui-smoke.mjs breaks the block's wrapping.
- Task 5: minor (deferred): README does not say that down ports, ports with unknown speed and disabled devices never appear in forecasts.
- Task 5: minor (deferred): ui-smoke.mjs hard-codes 127.0.0.1:8428 instead of dev-stack's VM_ADDR; a changed address silently falls back to the strict check.
- Final: minor (deferred): M-3 each hourly run re-reads 29 complete days that change once a day (~24× VictoriaMetrics load); cache per (tenant, local date) when tenants have thousands of ports.
- Final: minor (deferred): M-4 a port row with an empty name but an alias is labelled ifindex:<n> (same as Task 3's deferred minor).
- Final: minor (deferred): a counter glitch in one direction discards that day's valid value from the other direction (the >105 cut applies after taking the higher of in/out).

Catatan: beberapa butir di atas sudah diselesaikan kemudian, dan baris aslinya dibiarkan apa adanya.
- Peringatan Task 1 (pemanggil selalu mengirim 30 slot) dipenuhi oleh Task 2.
- Batas waktu VictoriaMetrics 15 detik (Task 2) diganti klien khusus job 120 detik (R30).
- Penjepit "±1 hari" dan `computed_at` yang tak dipakai (Task 4) diselesaikan oleh R30 dan R31.
- "in ±1 days" dalam bahasa Inggris (Task 4) diselesaikan oleh R31.
- README tentang port down, kecepatan tak diketahui dan perangkat nonaktif (Task 5) ditambahkan (R36).
- R37 (cek 7 hari) dibatalkan oleh R39.
