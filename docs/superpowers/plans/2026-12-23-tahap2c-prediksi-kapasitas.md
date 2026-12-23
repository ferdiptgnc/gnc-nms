# Stage 2c: Capacity Forecast Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Show which DHCP pools, ports and device memory will cross their threshold within 90 days, and when. The results appear on Ringkasan and under Laporan › Kapasitas.

**Architecture:**
- **Hourly job.** An hourly job in `internal/forecast` asks VictoriaMetrics for 30 daily maxima per candidate series, with one query per tenant per metric.
- **Fit.** A pure fit function in Go runs least squares and computes R² and the crossing date.
- **Storage.** Each run replaces a tenant's rows in `capacity_forecasts`, which keeps the 30 points so the UI can draw sparklines without querying VictoriaMetrics.

**Tech Stack:**
- Go (pgx/v5, chi/v5), VictoriaMetrics MetricsQL.
- React 19 + TypeScript.

**Spec:** `docs/superpowers/specs/2026-12-23-tahap2-tampilan-advance-design.md`. §11 is the main reference; §5, §8, §13 and §14 also apply.

**Depends on:** the 2a plan (`alerting.Thresholds`, UI kit) and the 2b plan (the Reports page with its tabs), both merged on the branch.

## Global Constraints

Everything in the 2a plan's Global Constraints applies. In addition:

**Candidates and thresholds**

| Candidate | Threshold | Text |
|---|---|---|
| DHCP pool `gnc_dhcp_pool_used_percent` | 100 | "Penuh" |
| Port utilisation, max(in,out)/speed, for ports that are up with speed > 0 | the applicable `if_util_high` threshold, else 80 | |
| Memory `gnc_mem_used_percent` | the applicable `mem_high` threshold, else 90 | |

**Fit**
- Needs at least 7 daily points out of 30.
- Ordinary least squares.
- An item is shown only when all of these hold:
  - slope > 0;
  - crossing within 90 days;
  - R² ≥ 0.3;
  - the current value is still below the threshold. Items already above it are covered by alerts.
- Days follow `GNC_TIMEZONE` (from 2b).

**Text**
- Crossing within 14 days: "Penuh ±N hari" or "80% ±N hari".
- Later: a date, "80% pada 8 Jan" or "Penuh pada 8 Jan".
- Detail line: device, port or pool, and the rate ("naik 2% per minggu").
- Empty panel: "Tidak ada yang diperkirakan melewati ambang dalam 90 hari."
- No "Aman" rows.

**Table and cadence**
- `capacity_forecasts` columns: tenant_id, device_id, kind, subject, current, slope_per_day, threshold, crosses_at, r2, points, computed_at.
- A run replaces the previous run's rows per tenant.
- The job runs hourly.

## Decisions this plan makes

- **`kind` values.** `pool`, `port` and `memory`.
- **`subject`.** The pool name, `ifindex:<n>`, or empty for memory.
- **Labels in the API.** Each item carries a `label`, computed from the port name and alias, or the pool name.
- **Day alignment.**
  - The job queries `max_over_time(<expr>[1d])` at step 86400 s.
  - Timestamps are the local midnights from D−29 to today; each value is the maximum of the preceding day.
  - Today's partial maximum is evaluated at `now`, giving up to 30 points.
- **Port expression.**
  - Two queries: `max_over_time((rate(gnc_if_in_octets_total{tenant="T"}[5m])*8)[1d:5m])` and the same for `out`.
  - Both are combined in Go with `speed_bps` from the ports table. Ports with `speed_bps = 0` or `oper_status <> 1` are skipped.
- **Memory.** `max by (device) (gnc_mem_used_percent{tenant="T"})`, inside `max_over_time(...[1d:5m])`.
- **Run now.**
  - `POST /api/v1/forecasts/run` (platform_admin only, audited) runs the job immediately and returns 202.
  - The dev stack uses it after importing synthetic metrics.
  - The job also runs 2 minutes after start, then every hour (`GNC_FORECAST_INTERVAL`, default `1h`, minimum `15m`).
- **API.**
  - `GET /api/v1/forecasts?tenant=&kind=&limit=` returns items sorted by `crosses_at` ascending.
  - Default limit 200, maximum 1000.
  - Fields: `id, tenant_id, tenant_name, device_id, hostname, kind, subject, label, current, slope_per_day, threshold, crosses_at, r2, points, computed_at`.

## Review Focus

1. **Counter resets and gaps** (device reboot, poller off for days) must not produce a false steep trend. Fewer than 7 points → no item; a single spike day with a low R² → no item. Test: Task 1.
2. **A port whose speed changes** (a 100M link upgraded to 1G) uses the current `speed_bps`, so the forecast drops instead of alarming. Test: Task 2 (the combination uses the current speed for every point).
3. **A tenant viewer** never sees another tenant's forecasts through `?tenant=`. Test: Task 3.
4. **The job failing for one tenant** (VictoriaMetrics timeout) must keep that tenant's previous rows and still process the other tenants. Test: Task 2.
5. **Flat and declining series** produce no item, and `crosses_at` is never in the past. Test: Task 1.

---

### Task 1: Fit function

**Files:**
- Create: `internal/forecast/fit.go`, `internal/forecast/fit_test.go`

**Interfaces:**
- Produces:

  ```go
  type Fit struct{ Slope, Intercept, R2, Current float64; Points int }
  func LinearFit(ys []float64) (Fit, bool)  // x = index 0..n-1, NaN entries skipped; false when < 7 valid points
  func Crossing(f Fit, threshold float64, today time.Time) (time.Time, bool)
  // true only if Slope > 0, R2 >= 0.3, fitted value at the last index < threshold,
  // and crossing day ≤ 90 days after today; returns the local midnight of the crossing day
  ```

- [ ] **Step 1: Write the failing tests**
  - `TestLinearFitPerfectLine`: 10, 12, …, 38 (15 points) → Slope 2, R² 1.
  - `TestTooFewPoints`: 6 valid points plus NaNs → false.
  - `TestCrossingDays`: slope 2 per day, last fitted value 92, threshold 100 → 4 days after `today`.
  - `TestNoCrossingWhenFlatOrDeclining`: slope 0 → false; slope −1 → false.
  - `TestNoCrossingWhenNoisy`: random noise around 50 (fixed seed) with R² < 0.3 → false.
  - `TestNoCrossingBeyond90Days`.
  - `TestNoCrossingWhenAlreadyAbove`: the last fitted value is ≥ the threshold → false.
  - `TestSpikeDay`: 29 days at 20% and one day at 95% → false.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/forecast`

  Expected: FAIL (package missing).

- [ ] **Step 3: Implement** per the Interfaces.
- [ ] **Step 4: Run the tests to verify they pass**

  Run: `go test -count=1 ./internal/forecast`. Expected: PASS.

- [ ] **Step 5: Commit** with message `forecast: least-squares fit and crossing date`.

### Task 2: Forecast job and storage

**Files:**
- Create: `internal/db/migrations/0011_capacity_forecasts.sql`
- Create: `internal/store/forecasts.go` (register `Forecasts`), `internal/store/forecasts_test.go`
- Create: `internal/forecast/job.go`, `internal/forecast/job_test.go`
- Modify: `internal/metrics/vm.go` (add a `QueryRange` that returns labelled series), `internal/config/config.go` (`ForecastInterval`), `cmd/gncnms/main.go`

**Interfaces:**
- Consumes:
  - `LinearFit` and `Crossing` (Task 1);
  - `alerting.Thresholds` (2a Task 2);
  - `store.Rules.Enabled`, `store.Ports`, `store.Devices.AllActive`;
  - `config.Timezone` (2b).
- Produces:

  ```sql
  CREATE TABLE capacity_forecasts (
    id BIGSERIAL PRIMARY KEY,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('pool','port','memory')),
    subject TEXT NOT NULL DEFAULT '',
    current DOUBLE PRECISION NOT NULL, slope_per_day DOUBLE PRECISION NOT NULL,
    threshold DOUBLE PRECISION NOT NULL, crosses_at TIMESTAMPTZ NOT NULL,
    r2 DOUBLE PRECISION NOT NULL, points JSONB NOT NULL, computed_at TIMESTAMPTZ NOT NULL);
  CREATE INDEX cf_tenant_cross ON capacity_forecasts(tenant_id, crosses_at);
  ```

  - `(*store.Forecasts).Replace(ctx, tenantID int64, items []Forecast) error`: one transaction.
  - `(*store.Forecasts).List(ctx, sc Scope, kind string, limit int) ([]Forecast, error)`: joins hostname, tenant name, port name and alias.
  - `metrics.(*VM).QueryRange(ctx, promql string, start, end time.Time, step time.Duration) ([]metrics.LabeledSeries, error)`, with `type LabeledSeries struct{ Labels map[string]string; Points [][2]float64 }`.
  - `forecast.Querier` interface `{ QueryRange(...) }`, so tests use a fake.
  - `forecast.NewJob(st *store.Store, q Querier, loc *time.Location, log *slog.Logger) *Job`, with `(*Job).RunOnce(ctx, now time.Time) error` and `(*Job).Run(ctx, interval time.Duration)`.

- [ ] **Step 1: Write the failing tests**
  - `TestJobPortUsesCurrentSpeed`:
    - the fake returns 30 daily in/out maxima rising from 40 to 70 Mbps;
    - the port's `speed_bps` is 100 Mbps → one `port` item with threshold 80 and `crosses_at` in the future;
    - with `speed_bps` 1 Gbps → no item.
  - `TestJobUsesRuleThreshold`: an `if_util_high` rule of 70 applies → item threshold 70.
  - `TestJobPoolThreshold100`.
  - `TestJobTenantFailureKeepsOldRows`:
    - the fake errors for tenant A only;
    - A's existing rows stay;
    - B's rows are replaced;
    - `RunOnce` returns an error naming A.
  - `TestForecastsReplaceAndScope`: Replace twice keeps only the second set; `List` with a scope of {A} hides B.
  - `TestQueryRangeParsesLabels` against an `httptest` server returning a VictoriaMetrics matrix.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/forecast ./internal/store ./internal/metrics -run 'Job|Forecasts|QueryRange'`

  Expected: FAIL.

- [ ] **Step 3: Implement** with the queries from Decisions. In `main.go`: `go job.Run(ctx, cfg.ForecastInterval)`; the first run happens after 2 minutes.
- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `forecast: hourly job over VictoriaMetrics daily maxima`.

### Task 3: Forecast API

**Files:**
- Create: `internal/api/forecasts.go`, `internal/api/forecasts_test.go`
- Modify: `internal/api/server.go` (`Server.RunForecast func(ctx context.Context) error`, wired in `main.go`)

**Interfaces:**
- Produces: `GET /forecasts` and `POST /forecasts/run` per the Decisions.

- [ ] **Step 1: Write the failing tests**
  - `TestForecastsScope`: a viewer of A with `?tenant=<B>` → empty list (`viewScope` narrowing).
  - `TestForecastsKindFilter`: an unknown kind → 400.
  - `TestForecastRunPermissions`: noc → 403; platform_admin → 202 with an audit row `forecast.run`.
  - `TestForecastLabels`: a port item's label is "sfp-sfpplus1 (uplink)" when the alias is "uplink"; a pool item's label is the pool name.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/api -run Forecast`. Expected: FAIL.

- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `api: capacity forecasts list and run-now`.

### Task 4: Web: Ringkasan panel and Laporan › Kapasitas

**Files:**
- Create: `web/src/pages/forecastData.ts`, `forecastData.test.mjs`, `web/src/components/ForecastSpark.tsx`
- Modify: `web/src/pages/Dashboard.tsx`, `web/src/pages/Reports.tsx` (show the Kapasitas tab), `web/src/api.ts`, i18n files

**Interfaces:**
- Consumes: `GET /forecasts`.
- Produces:
  - `forecastHeadline(f, today: Date, t): string`. Within 14 days: `"Penuh ±4 hari"` for pools, `"80% ±4 hari"` for others. Later: `"80% pada 8 Jan"`, or `"Penuh pada 8 Jan"` for pools.
  - `forecastRate(f, t): string`: `slope_per_day × 7`, rounded to 1 decimal with a comma; for example `"naik 2,1% per minggu"`.
  - `projection(points, slope, intercept, threshold): [number, number][]`: the dashed segment from the last point to the threshold crossing.
  - `<ForecastSpark points slope threshold/>`: a 30-point line, the dashed projection, and a dashed threshold line in `#D92D20`.

- [ ] **Step 1: Write the failing tests**
  - A headline 4 days out for a pool → "Penuh ±4 hari".
  - 16 days out for a port with threshold 80 → "80% pada 8 Jan" (today 2026-12-23).
  - Rate 0.3/day → "naik 2,1% per minggu".
  - `projection` ends at y = threshold.

- [ ] **Step 2: Run them to verify they fail** with `cd web && npm test`. Expected: FAIL.
- [ ] **Step 3: Implement**
  - **Ringkasan.** A "Prediksi kapasitas — tren 30 hari" panel under "Perlu tindakan", with the 5 soonest items. Each item shows the spark, the label, the device and rate, and the headline (red when within 14 days, amber otherwise). When empty, it shows the empty sentence from the Global Constraints.
  - **Laporan › Kapasitas.**
    - A kind `Select` (Semua / Pool DHCP / Port / Memori). For staff, a customer `Select` that sets `?tenant=`.
    - A table: perangkat, item, sekarang, ambang, perkiraan, laju, spark.
  - **"Hitung ulang".** A button for platform_admin that calls `POST /forecasts/run`.
- [ ] **Step 4: Verify** with `cd web && npm test && npm run typecheck && npm run build`. Expected: pass.
- [ ] **Step 5: Commit** with message `web: capacity forecast panel and report tab`.

### Task 5: Dev metrics, smoke and docs

**Files:**
- Create: `scripts/dev-metrics.py` (standard library only)
- Modify: `scripts/dev-stack.sh`, `scripts/ui-smoke.mjs`, `README.md`

- [ ] **Step 1: Write `dev-metrics.py`.**
  1. Log in to the dev API and read the demo device ids.
  2. POST 30 days of hourly samples to VictoriaMetrics at `http://127.0.0.1:8428/api/v1/import/prometheus`, with timestamps in ms:
     - `gnc_dhcp_pool_used_percent{pool="pool-tamu"}` on mikrotik-edge-01, rising from 60 to 90;
     - `gnc_if_*_octets_total` counters on mikrotik-edge-01 `sfp-sfpplus1`, whose daily peak rises from 40% to 66% of speed;
     - `gnc_mem_used_percent` on the cisco simulator, rising slowly.
  3. Call `POST /api/v1/forecasts/run`.

  It is idempotent: a marker sample `gnc_dev_history{kind="forecast"}` is checked first.
- [ ] **Step 2: Wire it into `dev-stack.sh`.** Run it after the seed and `dev-history.sql`.
- [ ] **Step 3: Extend the smoke run.** `ui-smoke.mjs` asserts the Ringkasan forecast panel lists "pool-tamu", and screenshots `/reports?tab=capacity` at both sizes.
- [ ] **Step 4: Run everything.**

  Run: `GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start && node scripts/ui-smoke.mjs && make unit && (cd web && npm test && npm run typecheck && npm run build)`

  Expected: all exit 0.
- [ ] **Step 5: Document and commit.**
  - Update `README.md`: the forecast rules, `GNC_FORECAST_INTERVAL` and "Hitung ulang".
  - Commit with message `dev: synthetic metrics for forecasts, smoke and docs for stage 2c`.
