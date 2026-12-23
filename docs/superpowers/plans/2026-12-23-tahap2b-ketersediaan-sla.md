# Stage 2b: Availability and SLA Reports Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** GNC and its customers see monthly availability per customer and per device against a per-customer SLA target, in:
- a report page with CSV export and a print layout;
- the Ringkasan strip and panel;
- NOC screen 3.

**Architecture:**
- **Recorder.** `internal/availability` holds a recorder fed by the poll scheduler's `OnResult`. It writes `device_status_periods` whenever a device's confirmed status changes, or when a device has no open period.
- **Heartbeat.** A heartbeat after every poll cycle writes `monitor_gaps` when more than 3 minutes pass between beats, which covers server downtime, restarts and stalls.
- **Calculator.** A pure calculator turns periods and gaps into day buckets in `GNC_TIMEZONE`. Thin API handlers serve JSON and CSV.

**Tech Stack:**
- Go (chi/v5, pgx/v5), PostgreSQL 16, `time/tzdata`.
- React 19 + TypeScript.

**Spec:** `docs/superpowers/specs/2026-12-23-tahap2-tampilan-advance-design.md`: §10 is the main reference; §5, §8, §9.5, §13 and §14 also apply.

**Depends on:** the stage 2a plan (`2026-12-23-tahap2a-tampilan-baru.md`), fully merged on the branch. This plan uses the 2a UI kit, `StatusStrip`, `Noc.tsx` and `nocData.ts`.

## Global Constraints

Everything in the 2a plan's Global Constraints applies. In addition:

- **Target.** `tenants.sla_target NUMERIC(6,3) NOT NULL DEFAULT 99.5`, range 90–100. Only `platform_admin` and `noc` may change it.
- **Periods.** Status values `up` | `down` | `unreachable`. Warnings count as up, because the confirmed status ignores pending warnings.
- **Availability.**
  - Device per day = up seconds / (up + down + unreachable seconds).
  - Days are cut at 00:00 in `GNC_TIMEZONE` (default `Asia/Jakarta`). Today is cut at now.
  - A day with no monitored time has no value.
  - Unreachable counts as unavailable. Reports still show down and unreachable durations separately.
  - Customer = Σ up seconds / Σ monitored seconds over all its devices.
- **Customer outage duration** ("Lama gangguan") is the union of intervals when at least one device is down or unreachable. It is not device-hours.
- **Day colours.**
  - Green: no outage.
  - Yellow: an outage, but the day is still at or above target.
  - Red: below target.
  - Empty: in the future or not monitored.
- **Deleted devices.** History survives deletion: `device_id` becomes NULL and the stored hostname copy stays.
- **Monitor gaps.** Gaps longer than 3 minutes between heartbeats are excluded from monitored time for every device. A network-side outage of GNC NMS itself still counts.
- **Backfill.** On first start with an empty periods table, periods are built from the existing `became_up`/`became_down`/`unreachable` events.
  - Months with partial data carry "Data mulai {tanggal}".
- **Retention.** Periods and gaps are kept 24 months.
- **Number format.** Percentages use an Indonesian comma with 2 decimals ("99,96%"). Durations follow the existing `fmtDuration` style ("5 j 31 mnt").

## Decisions this plan makes

- **Period writes.**
  - The recorder keeps the last written status per device in memory. It writes only on a change, or the first time it sees a device since start, after checking the DB for an open period.
  - The scheduler code is untouched apart from an `OnCycle` hook.
- **Heartbeat sources and gap limit.**
  - The spec asks for a beat every minute while polling runs.
  - Beats come from the end of every poll cycle and from poll results, throttled to one write per 30 s, so a long cycle still beats.
  - The gap limit is `max(3m, 3 × GNC_POLL_INTERVAL)`. That is 3 minutes at the 60 s default, but a slower interval does not turn every cycle into a gap.
- **Where periods are written.** From the scheduler's `OnResult`, which runs right after `process()` has written that poll's events. This is the same point in the flow as the event log, and the transition is one transaction.
- **Period reason.** Periods store `reason` (the device's `status_reason` at the transition) for the "5 gangguan terlama" table.
- **Disable and delete.** Disabling a device closes its open period. Deleting it closes the period and nulls `device_id` through `ON DELETE SET NULL`. Re-enabling opens a new period on the next poll.
- **Ringkasan strip with several customers.** It shows the scope-wide achieved %. In place of a single target, the note reads "N pelanggan di bawah target"; with one customer in scope it reads "target 99,5%".
- **API shapes.**
  - `GET /availability?month=` → `{month, timezone, tenants: [TenantMonth]}`.
  - `GET /availability/{tenantId}?month=` → `{tenant: TenantMonth, devices: [DeviceMonth], incidents: [Incident]}`.
  - `GET /availability.csv?month=&tenant=` → `text/csv`. Columns: `tanggal,pelanggan,perangkat,menit_up,menit_down,menit_tak_terjangkau,persen`.
  - `month` is `YYYY-MM`. The default is the current month in `GNC_TIMEZONE`. More than 24 months back → 400.
- **`noc` editing tenants.** `noc` may `PATCH /tenants/{id}` with only `sla_target`. Any other field from `noc` is ignored, and the field is not saved.

## Review Focus

1. **Month boundaries across timezones.** A device down 23:30–00:30 WIB counts 30 minutes on each day, and a down period spanning the month end splits correctly. Test: Task 2.
2. **Server restart in the middle of an outage.** The open period stays open across the restart; the restart gap is excluded. A device that went down while GNC NMS was off starts its down period at the first poll after the restart, not earlier. Tests: Task 2, Task 3.
3. **Deleting the worst device mid-month** must not raise the customer's figure for that month. Test: Task 3.
4. **A customer with no devices**, or a month before any data, shows "—" and an explanatory note, never 100% or NaN. Test: Task 2 (calculator) and Task 5 (`reportData`).
5. **A tenant viewer** requesting another tenant's `/availability/{id}` or CSV gets 404. The scope-wide list shows only their tenant. Test: Task 4.

---

### Task 1: Schema, config and stores

**Files:**
- Create: `internal/db/migrations/0010_availability.sql`
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `cmd/gncnms/main.go` (`import _ "time/tzdata"`)
- Create: `internal/store/periods.go`, `internal/store/periods_test.go`; register `Periods` and `Monitor` in `store.New`
- Modify: `internal/store/tenants.go` (`SLATarget float64 json:"sla_target"` in `Tenant`, Create and Update)

**Interfaces:**
- Produces:

  ```sql
  ALTER TABLE tenants ADD COLUMN sla_target NUMERIC(6,3) NOT NULL DEFAULT 99.5 CHECK (sla_target BETWEEN 90 AND 100);
  CREATE TABLE device_status_periods (
    id BIGSERIAL PRIMARY KEY,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id BIGINT REFERENCES devices(id) ON DELETE SET NULL,
    hostname TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('up','down','unreachable')),
    reason TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ);
  CREATE UNIQUE INDEX dsp_open_unique ON device_status_periods(device_id) WHERE ended_at IS NULL;
  CREATE INDEX dsp_tenant_time ON device_status_periods(tenant_id, started_at);
  CREATE TABLE monitor_gaps (id BIGSERIAL PRIMARY KEY, started_at TIMESTAMPTZ NOT NULL, ended_at TIMESTAMPTZ NOT NULL);
  CREATE TABLE monitor_heartbeat (id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1), beat_at TIMESTAMPTZ NOT NULL);
  ```

  - `config.Config.Timezone *time.Location`, from env `GNC_TIMEZONE` (default `Asia/Jakarta`). An unknown zone is a startup error.
  - `type Period struct{ ID, TenantID int64; DeviceID *int64; Hostname, Status, Reason string; StartedAt time.Time; EndedAt *time.Time }`.
  - `(*store.Periods).Transition(ctx, tenantID, deviceID int64, hostname, status, reason string, at time.Time) error`:
    - in one transaction, close the open period at `at` (when its status differs) and insert the new one;
    - when the open period already has `status`, do nothing.
  - `(*store.Periods).Close(ctx, deviceID int64, at time.Time) error`.
  - `(*store.Periods).OpenStatus(ctx, deviceID int64) (string, bool, error)`.
  - `(*store.Periods).Range(ctx, tenantIDs []int64, from, to time.Time) ([]Period, error)`: periods overlapping `[from,to)`.
  - `(*store.Periods).Empty(ctx) (bool, error)`.
  - `(*store.Periods).Backfill(ctx) (int, error)`: rebuilds periods from events of kinds `became_up` → up, `became_down` → down and `unreachable` → unreachable, ordered by device and time. Each event closes the previous period; the last one stays open.
  - `(*store.Periods).Purge(ctx, before time.Time) (int64, error)`: deletes periods and gaps that ended before `before`.
  - `(*store.Monitor).Beat(ctx, now time.Time, maxGap time.Duration) (gap bool, err error)`: when the previous beat is older than `maxGap`, insert a gap `[prev, now)`; then upsert the beat.
  - `(*store.Monitor).Gaps(ctx, from, to time.Time) ([][2]time.Time, error)`.

- [ ] **Step 1: Write the failing tests**
  - `TestTransitionClosesAndOpens`: up at t0, down at t1 → two rows, the first with `ended_at=t1`; a second down at t2 → unchanged.
  - `TestDeleteKeepsHistory`: delete the device → rows remain with `device_id` NULL and the hostname kept.
  - `TestBackfillFromEvents`: events up(t0), down(t1), up(t2) → 3 periods, the last open.
  - `TestBeatRecordsGap`: beat at t, then t+1m → no gap; then t+10m → one gap `[t+1m, t+10m)`.
  - `TestPurge24Months`.
  - `TestTenantSLATargetBounds`: 89.9 → `ErrInvalid` from the CHECK (map the constraint violation to `ErrInvalid`).
  - Config: `GNC_TIMEZONE=Europe/Berlin` loads; `Nope/Zone` errors; the default is `Asia/Jakarta`.

- [ ] **Step 2: Run them to verify they fail**

  Run: `bash scripts/dev-db.sh && go test -count=1 ./internal/store ./internal/config -run 'Transition|DeleteKeepsHistory|Backfill|Beat|Purge24|SLATarget|Timezone'`

  Expected: FAIL (undefined, and no migration yet).

- [ ] **Step 3: Implement** per the Interfaces.
- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `store: status periods, monitor gaps, tenant SLA target, GNC_TIMEZONE`.

### Task 2: Availability calculator

**Files:**
- Create: `internal/availability/calc.go`, `internal/availability/calc_test.go`

**Interfaces:**
- Consumes: `store.Period` (Task 1).
- Produces:

  ```go
  type Day struct{ Date string; Up, Down, Unreach int64; Pct *float64; State string } // State: "ok"|"minor"|"breach"|"none"
  type DeviceMonth struct{ DeviceID *int64; Hostname string; Days []Day; Achieved *float64; DownS, UnreachS int64 }
  type TenantMonth struct{ TenantID int64; Name string; Target float64; Days []Day; Achieved *float64; OutageS, DownS, UnreachS int64; DataFrom *string }
  type Incident struct{ Hostname, Status, Reason string; StartedAt time.Time; EndedAt *time.Time; DurationS int64 }
  func MonthBounds(month string, loc *time.Location) (from, to time.Time, days int, err error)
  func Devices(periods []store.Period, gaps [][2]time.Time, from, to, now time.Time, loc *time.Location, target float64) []DeviceMonth
  func Tenant(devs []DeviceMonth, periods []store.Period, gaps [][2]time.Time, from, to, now time.Time, loc *time.Location, id int64, name string, target float64) TenantMonth
  func Incidents(periods []store.Period, from, to, now time.Time, n int) []Incident // longest n down/unreachable, clipped to the window
  ```

  - Pct = 100 × up / (up + down + unreach). nil when the denominator is 0.
  - State:
    - `none` when Pct is nil;
    - `ok` when down + unreach = 0;
    - `minor` when Pct ≥ target;
    - otherwise `breach`.
  - `OutageS` is the union of all devices' down and unreachable intervals within the window, minus gaps.
  - `DataFrom` is set when the earliest period start is after `from`.

- [ ] **Step 1: Write the failing tests**
  - `TestDaySplitAtLocalMidnight`, with loc `Asia/Jakarta`: down from 23:30 to 00:30 WIB gives day N down 1800 and day N+1 down 1800.
  - `TestMonthEndSplit`: a period from Dec 31 23:00 WIB to Jan 1 01:00 WIB, computed for December, counts 3600 s.
  - `TestTodayClippedToNow`: with `now` at 12:00, today's denominator is 12 h and later days are `none`.
  - `TestGapExcluded`: 1 h of gap inside an up period lowers the denominator by 3600 and changes neither up nor down.
  - `TestTenantOutageUnion`: devices A (down 10:00–11:00) and B (down 10:30–11:30) → `OutageS` = 5400; Σ device-down = 7200.
  - `TestStates`: 100% → ok; 99.8 with target 99.5 → minor; 99.0 → breach; no data → none with Pct nil.
  - `TestNoDevices`: `Tenant` with no devices → Achieved nil and all days `none`.
  - `TestIncidentsLongestFirst`.
  - `TestMonthBoundsBadInput`: "2026-13" errors; "2026-02" gives 28 days.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/availability`

  Expected: FAIL (package missing).

- [ ] **Step 3: Implement** with interval arithmetic in UTC, bucketed by `time.Date(y,m,d,0,0,0,0,loc)` boundaries.
- [ ] **Step 4: Run the tests to verify they pass**

  Run: `go test -count=1 ./internal/availability`. Expected: PASS.

- [ ] **Step 5: Commit** with message `availability: day buckets, tenant outage union, incidents`.

### Task 3: Recorder, heartbeat and wiring

**Files:**
- Create: `internal/availability/recorder.go`, `internal/availability/recorder_test.go`
- Modify: `internal/poller/scheduler.go` (add an `OnCycle func(at time.Time)` field, called at the end of `RunCycle`)
- Modify: `internal/api/devices.go` (close the period on disable and on delete)
- Modify: `cmd/gncnms/main.go`

**Interfaces:**
- Consumes: the Task 1 stores.
- Produces:
  - `NewRecorder(st *store.Store, pollInterval time.Duration, log *slog.Logger) *Recorder`.
  - `(*Recorder).Observe(ctx, d store.Device, confirmed, reason string, at time.Time)`. It ignores `confirmed` values other than up, down and unreachable.
  - `(*Recorder).Beat(ctx, at time.Time)`: skips the write when the last write was less than 30 s ago. `maxGap` = `max(3m, 3 × poll interval)`.
  - `(*Recorder).Start(ctx)`: backfill when the periods table is empty, then a daily `Purge(now − 24 months)`.
  - Server hook `Server.DeviceRemoved func(ctx context.Context, deviceID int64)`, called after a disable or delete. Main wires it to `Periods.Close`.

- [ ] **Step 1: Write the failing tests**
  - `TestObserveWritesOnlyOnChange`: with a counting fake around `Periods`, observe up, up, up, down → 2 transitions.
  - `TestObserveAfterRestartReadsOpen`: a new recorder with an existing open `down` period, observing down, makes no write.
  - `TestObserveIgnoresUnknown`: an empty `confirmed` is ignored.
  - `TestBeatThrottled`: beats at t, t+10 s and t+40 s → 2 writes.
  - `TestMaxGapFollowsPollInterval`: a 5 m poll interval → `maxGap` 15 m; 60 s → 3 m.
  - API test `TestDisableClosesPeriod`: PATCH `disabled: true` → the device has no open period.
  - API test `TestDeleteMidMonthKeepsFigure`:
    1. Seed a down period for the device.
    2. Delete the device.
    3. Assert `GET /availability/{tenant}` (Task 4) still counts its down seconds.

    This test is added in Task 4 once the endpoint exists; it is listed here because the hook is built in this task.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/availability ./internal/api -run 'Observe|DisableClosesPeriod'`

  Expected: FAIL.

- [ ] **Step 3: Implement.**
  - In `main.go`:
    - inside `sched.OnResult`, call `recorder.Observe(ctx, o.Device, o.State.Confirmed, o.State.Reason, o.Result.At)` and `recorder.Beat(ctx, o.Result.At)`;
    - set `sched.OnCycle = func(at time.Time){ recorder.Beat(ctx, at) }`;
    - `go recorder.Start(ctx)`.
  - Call `recorder.Beat` once at startup, before the scheduler runs, so downtime before a restart becomes a gap.

- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `availability: record status periods and monitor heartbeats`.

### Task 4: Availability API and tenant target

**Files:**
- Create: `internal/api/availability.go`, `internal/api/availability_test.go`
- Modify:
  - `internal/api/admin.go`: `updateTenant` lets `noc` change `sla_target` only;
  - `internal/api/devices.go`: `dashboardResponse.Availability`;
  - `internal/api/server.go`: routes, plus `Server.Timezone *time.Location` set from config in `main.go`.

**Interfaces:**
- Consumes: `availability.*` (Task 2), `store.Periods.Range`, `store.Monitor.Gaps`.
- Produces:
  - routes `GET /availability`, `GET /availability/{tenantId}` and `GET /availability.csv`, with the shapes from the Decisions;
  - `dashboardResponse.Availability *struct{ Month string; Achieved *float64; Target *float64; Below int }` with `json:"availability"`. `Target` is set only when the scope has exactly one tenant; `Below` = number of tenants under target.

- [ ] **Step 1: Write the failing tests**
  - `TestAvailabilityScope`: a viewer of A gets one tenant in the list; `/availability/{B}` → 404; the CSV for B → 404.
  - `TestAvailabilityMonthValidation`: `2026-13` → 400; 25 months back → 400; empty → the current month.
  - `TestAvailabilityCSV`: header line exactly `tanggal,pelanggan,perangkat,menit_up,menit_down,menit_tak_terjangkau,persen`; one row per device per day with data; `Content-Disposition` filename `ketersediaan-<slug>-<YYYY-MM>.csv`.
  - `TestDeleteMidMonthKeepsFigure` (from Task 3).
  - `TestNocMaySetSLATargetOnly`: a noc PATCH of `{sla_target: 99.9, name: "X"}` → 200 with the target changed and the name unchanged; a tenant_admin PATCH → 403; 101 → 400.
  - `TestDashboardAvailabilityBelow`: two tenants, one under target → `below: 1`, `target: null`.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/api -run 'Availability|SLATarget|DeleteMidMonth|DashboardAvailability'`

  Expected: FAIL.

- [ ] **Step 3: Implement** per the Interfaces. Load the periods for all scope tenants in one `Range` call and group them in Go.
- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `api: availability reports, CSV export, SLA target for NOC`.

### Task 5: Laporan › Ketersediaan page

**Files:**
- Create: `web/src/pages/Reports.tsx`, `web/src/pages/reportData.ts`, `reportData.test.mjs`, `web/src/components/DayBars.tsx`, `web/src/styles/report.css`
- Modify:
  - `web/src/styles/print.css`;
  - `web/src/main.tsx` (route `/reports`, with `?tab=availability|capacity` and `?tenant=&month=`);
  - `web/src/components/shell/Rail.tsx` (show "Laporan");
  - `web/src/api.ts`;
  - i18n files.

**Interfaces:**
- Consumes: the Task 4 endpoints.
- Produces:
  - `monthOptions(now: Date, tz = "Asia/Jakarta", n = 24): {value: "YYYY-MM", label: "Desember 2026"}[]`, newest first.
  - `fmtPct(v: number | null): string`: `99.956` → `"99,96%"`, null → `"—"`.
  - `dayClass(state): "ok" | "minor" | "breach" | "none"`.
  - `<DayBars days={Day[]} compact?/>`: one bar per day with a tooltip showing the date, % and down/unreachable minutes.

- [ ] **Step 1: Write the failing tests**
  - `monthOptions` for 2026-12-23 starts "2026-12 Desember 2026" and has 24 entries, the last "2025-01".
  - `fmtPct(100)` → "100,00%", `fmtPct(null)` → "—".
  - `dayClass("breach")` → "breach".

- [ ] **Step 2: Run them to verify they fail** with `cd web && npm test`. Expected: FAIL.
- [ ] **Step 3: Implement**
  - Tabs: Ketersediaan, plus Kapasitas, hidden until 2c.
  - Month `Select`.
  - Staff table, per customer: nama, target, 31 bars, tercapai (red text below target), lama gangguan with a tooltip "Waktu ketika setidaknya satu perangkat down atau tak terjangkau".
  - A row opens the detail: per-device bars, "5 gangguan terlama", and a "Data mulai {tanggal}" note when present.
  - Tenant users land directly on their detail.
  - "Unduh CSV" is a link to the CSV endpoint.
  - "Cetak" calls `window.print()`. The print CSS shows an A4 header "Laporan ketersediaan {pelanggan}, {bulan}" and hides the shell.
- [ ] **Step 4: Verify** with `cd web && npm test && npm run typecheck && npm run build`. Expected: pass.
- [ ] **Step 5: Commit** with message `web: availability report with day bars, CSV and print`.

### Task 6: Ringkasan, Pelanggan and NOC screen 3

**Files:**
- Modify: `web/src/pages/Dashboard.tsx`, `web/src/pages/dashboardData.ts` (+ test), `web/src/pages/Tenants.tsx`, `web/src/pages/Noc.tsx`, `web/src/pages/nocData.ts` (+ test), i18n files

**Interfaces:**
- Consumes:
  - `dashboard.availability`;
  - `GET /availability?month=<current>`;
  - `DayBars`, `fmtPct` (Task 5).
- Produces:
  - `stripItems` gains the sixth item "Ketersediaan {bulan}". Its note is `target {x}` or `{n} pelanggan di bawah target`. It is hidden when `availability` is absent.
  - `worstTenants(list: TenantMonth[], n = 4)`: ascending by achieved, nulls last.
  - Rotation `total` becomes 3.

- [ ] **Step 1: Write the failing tests**
  - `stripItems` with availability `{achieved: 99.96, target: 99.5}` → 6 items, the last note "target 99,5%"; with `{below: 2, target: null}` → note "2 pelanggan di bawah target".
  - `worstTenants` order.
  - Rotation over 3 screens.
- [ ] **Step 2: Run them to verify they fail** with `cd web && npm test`. Expected: FAIL.
- [ ] **Step 3: Implement**
  - Ringkasan: the availability segment, plus the "Ketersediaan per pelanggan" panel below the map: the 4 worst, compact `DayBars`, and a "Laporan SLA" link. For tenant users, per device.
  - Pelanggan: a target column, and a number field (90–100, step 0.1) in the edit modal for platform_admin and noc.
  - NOC screen 1: adds the big number "Ketersediaan {bulan}" after Up.
  - NOC screen 3: lists all customers with day bars and achieved %, sorted worst first.
- [ ] **Step 4: Verify** with `cd web && npm test && npm run typecheck && npm run build`. Expected: pass.
- [ ] **Step 5: Commit** with message `web: availability on Ringkasan, SLA target, NOC screen 3`.

### Task 7: Dev history, smoke and docs

**Files:**
- Create: `scripts/dev-history.sql`
- Modify: `scripts/dev-stack.sh` (apply `dev-history.sql` with `psql` after the seed, dev only), `scripts/ui-smoke.mjs`, `README.md`

- [ ] **Step 1: Write `dev-history.sql`.**
  - It is idempotent: it does nothing when any period starts more than 2 days ago.
  - For each demo device, insert 30 days of periods with a few outages, so that the screenshots show green, yellow and red bars:
    - `router-cabang-bogor`: 5 h 16 m down, today;
    - `mikrotik-edge-01`: two 4-minute outages;
    - `sw`-style devices: clean.
- [ ] **Step 2: Extend the smoke run.** `ui-smoke.mjs` visits `/reports`, the detail of `PT Demo Nusantara`, and `/noc?layar=3`, at both sizes. A viewer requesting `/api/v1/availability/<other tenant>` must get 404.
- [ ] **Step 3: Run it.**

  Run: `GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start && node scripts/ui-smoke.mjs && make unit && (cd web && npm test && npm run typecheck && npm run build)`

  Expected: all exit 0.
- [ ] **Step 4: Visual check.** Compare the Ringkasan screenshot with `advance-ringkasan.png` (availability panel) and fix deviations.
- [ ] **Step 5: Document and commit.**
  - Update `README.md`: what the SLA counts and what it excludes, `GNC_TIMEZONE`, and the CSV.
  - Commit with message `dev: availability history seed, smoke and docs for stage 2b`.
