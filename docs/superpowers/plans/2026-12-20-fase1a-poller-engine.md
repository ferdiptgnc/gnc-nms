# Phase 1a: Universal SNMP Poller Engine Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** GNC staff define SNMP pollers (scalar or table) as data in the UI, test them against a real device, assign them to devices, and every viewer sees the results as graphs and tables and can alert on them; staff can also walk a device and resolve OID names from MIBs.

**Architecture:** Poller definitions live in PostgreSQL (`pollers`) as JSONB shaped by Go types in `internal/store`. A new package `internal/custompoll` validates definitions, parses formulas, runs pollers over the existing `snmpx.Client`, turns results into VictoriaMetrics samples under hard caps, and schedules runs separately from the 60 s health poll. Latest values go to `poller_rows`; run status to `poller_state`. A new `internal/mib` package resolves OID names from embedded IETF MIBs plus uploaded ones. The alert engine gets a `poller_value` rule kind fed by custom-poll outcomes.

**Tech Stack:** Go 1.24 (gosnmp, pgx/v5, chi/v5), new dependency `github.com/sleepinggenius2/gosmi` (MIT); PostgreSQL 16; VictoriaMetrics; React 19 + TypeScript + Vite.

**Spec:** `docs/superpowers/specs/2026-12-20-fase1-poller-universal-design.md` (stage 1a = sections 6, 7, 8, 11.2 `poller_value`, 12, 13, 14). Stages 1b (vendor packs) and 1c (clients, RouterOS API, `dhcp_pool_usage`) are separate plans.

## Global Constraints

- Only `platform_admin` and `noc` may list/create/edit/delete pollers, run Uji and SNMP walk; only `platform_admin` uploads/deletes MIBs.
- Cross-tenant scope (`all`, `vendors`, `models`, `tags`) may be set only by `platform_admin`; `noc` may assign only through `device_ids` inside its assigned tenants, and may edit/delete only pollers whose scope satisfies that.
- Tenants (`tenant_admin`, `tenant_viewer`) never receive `definition`, OIDs, or MIB names; they get poller key, name, field names/types/units/enum labels, and values.
- Empty scope assigns to nothing; "every device" only via `"all": true`.
- Builtin pollers (`builtin=true`) are immutable except `enabled`; "copy" creates `builtin=false`.
- `interval_seconds` ≥ 60 and ≤ 86400; default 300 for `table`, 60 for `scalar`.
- `max_rows` 1..5000, default 2000. Walk `max_rows` ≤ 5000, default 1000. Run, walk and Uji time out after 30 s. Uji returns at most the first 20 rows.
- Merged scalar GETs carry at most 20 OIDs per call.
- At most 200 rows per (device, poller) become series per graph field; at most `GNC_POLLER_MAX_SERIES` (default 2000) series per device across all custom pollers; `GNC_CUSTOM_WORKERS` default 8.
- Scheduling jitter ≤ 10 % of the interval; one custom-poll SNMP session per device at a time; skip devices that are disabled, have no SNMP credential, or have status `down`/`unreachable`.
- Formula grammar: numbers, field names, `+ - * /`, parentheses, unary minus, `min(a,b)`, `max(a,b)`, `abs(a)`; ≤ 200 characters; inputs only non-formula `gauge` fields; missing input or division by zero → no value.
- Metric names exactly `gnc_poller_value`, `gnc_poller_counter`, `gnc_poller_rows`; labels `tenant`, `device`, `poller` (key), `field`, `row` (SNMP index, `"0"` for scalar), `label` (≤ 64 runes, tables only).
- Poller key matches `^[a-z0-9][a-z0-9_.-]{0,63}$`; field name matches `^[a-z][a-z0-9_]{0,31}$`.
- Walk: one per device at a time (HTTP 409), 10 per minute per user (HTTP 429). Audit actions `snmp.walk`, `poller.test`, `poller.create`, `poller.update`, `poller.delete`, `poller.copy`, `mib.upload`, `mib.delete`.
- MIB upload ≤ 2 MB; only IETF MIBs are bundled (SNMPv2-SMI, SNMPv2-TC, SNMPv2-CONF, SNMPv2-MIB, IANAifType-MIB, IF-MIB, ENTITY-MIB, ENTITY-SENSOR-MIB, HOST-RESOURCES-MIB, POWER-ETHERNET-MIB, BRIDGE-MIB, Q-BRIDGE-MIB, LLDP-MIB, plus the modules they import).
- Disabling or deleting a poller deletes its `poller_rows` and `poller_state`.
- When a device first hits a cap, record one event `poller_limited`: `Poller <name> dibatasi di perangkat <hostname>`.
- UI follows `DESIGN.md`: Indonesian-first copy through `web/src/i18n/{id,en}.ts`; no ALL-CAPS labels, no middot/arrow/em-dash in UI strings, no emoji. Code and comments in English.
- Every commit message ends with the two attribution lines given for this session.

## Review Focus

1. **Ragged tables** (a column missing for some indexes, extra indexes in one column): the row exists with that field `nil`, formulas give no value, nothing panics. Test in Task 5.
2. **Injection through names**: a poller key, field, or label value containing `"`, `}`, newline, or non-UTF-8 must never reach PromQL or VictoriaMetrics unescaped. Tests in Tasks 6 and 9.
3. **Slow device**: a run that lasts longer than its interval must not start a second session or pile up runs. Test in Task 7.
4. **Device deleted or disabled mid-cycle**: the scheduler drops it, row writes return `ErrNotFound` without crashing the loop. Test in Task 7.
5. **Enum value outside the map**: shown as the raw number text, compared as text by `poller_value` rules. Tests in Tasks 5 and 10.

---

### Task 1: SNMP client additions

**Files:**
- Modify: `internal/snmpx/client.go`
- Test: `internal/snmpx/client_test.go` (create if absent)

**Interfaces:**
- Produces: `func (v Value) Type() string` → `"int" | "uint" | "octets" | "oid" | ""`; new `Client` method `WalkLimit(ctx context.Context, root string, max int) (pdus []PDU, truncated bool, err error)`.

- [ ] **Step 1: Write failing tests** `TestValueType` (each constructor maps to its type name; zero `Value{}` → `""`) and `TestFakeWalkLimit` (fake with 5 rows under root: `max=3` → 3 PDUs in OID order and `truncated=true`; `max=10` → 5 and `false`).
- [ ] **Step 2: Run** `go test ./internal/snmpx -run 'TestValueType|TestFakeWalkLimit'` → FAIL (undefined).
- [ ] **Step 3: Implement.** Add `WalkLimit` to the `Client` interface, `Fake`, and `gsClient`. In `gsClient` use `g.BulkWalk` (v2c/v3) or `g.Walk` (v1) with a walk function that returns an unexported sentinel error once `max` PDUs are collected; treat the sentinel as success with `truncated=true`. Keep `Walk` unchanged. Update any other `Client` implementations in tests (`grep -rn "Walk(ctx" internal`).
- [ ] **Step 4: Run** `go vet ./... && go test ./internal/...` → PASS.
- [ ] **Step 5: Commit** `feat(snmpx): value type names and bounded walks`.

### Task 2: Schema and stores

**Files:**
- Create: `internal/db/migrations/0004_pollers.sql`, `internal/store/pollers.go`, `internal/store/mibs.go`
- Modify: `internal/store/store.go` (register `Pollers`, `Mibs`)
- Test: `internal/store/pollers_test.go`

**Interfaces:**
- Produces (package `store`):
  - `PollerField{Name, OID, Type, Unit string; Enum map[string]string; Formula, MIB string; Hidden bool}` (JSON keys `name, oid, type, unit, enum, formula, mib, hidden`, omitempty except name/type).
  - `PollerDefinition{Table string; Fields []PollerField; Label string; Graph []string; Count bool; MaxRows int; FeedsClients string}` (JSON `table, fields, label, graph, count, max_rows, feeds_clients`).
  - `PollerScope{All bool; Vendors, Models, Tags []string; DeviceIDs, ExcludeTenants []int64}` (JSON `all, vendors, models, tags, device_ids, exclude_tenants`).
  - `Poller{ID int64; TenantID *int64; Key, Name, Kind string; Definition PollerDefinition; Scope PollerScope; IntervalSeconds int; Enabled, Builtin bool; PackVersion int; CreatedBy, UpdatedBy *int64; CreatedAt, UpdatedAt time.Time}`.
  - `PollerRow{Index string \`json:"idx"\`; Values map[string]any \`json:"values"\`}`.
  - `PollerState{DeviceID, PollerID int64; LastRunAt time.Time; LastOKAt *time.Time; LastError string; DurationMs, Rows int; Limited bool}`.
  - `PollerSnapshot{PollerID int64; Rows []PollerRow; UpdatedAt time.Time; State *PollerState}`.
  - `(*Pollers)`: `Create(ctx, p Poller) (Poller, error)`, `Get(ctx, id int64) (Poller, error)`, `List(ctx) ([]Poller, error)`, `Enabled(ctx) ([]Poller, error)`, `Update(ctx, p Poller) (Poller, error)`, `SetEnabled(ctx, id int64, on bool) (Poller, error)`, `Delete(ctx, id int64) error`, `ReplaceRows(ctx, tenantID, deviceID, pollerID int64, rows []PollerRow, at time.Time) error`, `SaveState(ctx, s PollerState) error`, `States(ctx, pollerID int64) ([]PollerState, error)`, `DeviceSnapshot(ctx, sc Scope, deviceID int64) ([]PollerSnapshot, error)`.
  - `Mib{ID int64; Module, Filename string; Source string \`json:"-"\`; Size int; UploadedBy *int64; UploadedAt time.Time}`; `(*Mibs)`: `Add(ctx, m Mib) (Mib, error)`, `List(ctx) ([]Mib, error)` (no source), `Sources(ctx) (map[string]string, error)`, `Delete(ctx, id int64) error`.

- [ ] **Step 1: Write the migration** with tables `pollers` (columns per spec §6.1; `key TEXT NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9][a-z0-9_.-]{0,63}$')`, `kind CHECK IN ('scalar','table')`, `interval_seconds CHECK BETWEEN 60 AND 86400`, `tenant_id` nullable FK `ON DELETE CASCADE`, `created_by/updated_by` FK users `ON DELETE SET NULL`), `poller_rows (device_id FK devices CASCADE, poller_id FK pollers CASCADE, idx TEXT, tenant_id FK tenants CASCADE, data JSONB, updated_at, PRIMARY KEY (device_id, poller_id, idx))`, `poller_state (device_id, poller_id, last_run_at, last_ok_at NULL, last_error TEXT DEFAULT '', duration_ms INT, rows INT, limited BOOL DEFAULT false, PRIMARY KEY (device_id, poller_id))` with the same FKs, `mibs (id, module TEXT UNIQUE, filename, source TEXT CHECK (octet_length(source) <= 2097152), uploaded_by FK users SET NULL, uploaded_at)`.
- [ ] **Step 2: Write failing tests:**
  - `TestPollerCRUD`: create → get equals input (definition and scope round-trip); duplicate key → `ErrConflict`; bad kind → `ErrInvalid`.
  - `TestBuiltinPollerImmutable`: inserted with `Builtin: true`; `Update` → `ErrInvalid`; `Delete` → `ErrInvalid`; `SetEnabled(false)` succeeds.
  - `TestSetEnabledFalseClearsRows`: rows and state saved for a device; `SetEnabled(false)` → `DeviceSnapshot` empty.
  - `TestReplaceRows`: replace `{1,2,3}` then `{2,4}` → snapshot indexes exactly `{2,4}` in OID order; deleted device → `ErrNotFound`.
  - `TestDeviceSnapshotScope`: tenant B scope reading tenant A's device → `ErrNotFound`.
  - `TestMibs`: add, duplicate module → `ErrConflict`, `List` has no source, `Sources` maps module → text.
- [ ] **Step 3: Run** `go test ./internal/store -run 'Poller|Mib|ReplaceRows|SetEnabled|DeviceSnapshot'` → FAIL.
- [ ] **Step 4: Implement** following the existing repository pattern (`one`/`many` helpers, `conflict`, `invalidOnCheck`, `notFound`). Map FK violation `23503` to `ErrNotFound` in `ReplaceRows`/`SaveState`. `ReplaceRows` runs in one transaction: delete rows of (device, poller) whose idx is not in the new set, then upsert.
- [ ] **Step 5: Run** `make unit` → PASS.
- [ ] **Step 6: Commit** `feat(store): pollers, poller rows and state, MIB storage`.

### Task 3: Formula parser

**Files:**
- Create: `internal/custompoll/formula.go`
- Test: `internal/custompoll/formula_test.go`

**Interfaces:**
- Produces: `type Expr struct{ /* unexported */ }`; `ParseFormula(src string, allowed map[string]bool) (*Expr, error)`; `func (e *Expr) Eval(vars map[string]float64) (float64, bool)`; `func (e *Expr) Vars() []string`.

- [ ] **Step 1: Write failing table test** `TestFormula`: `"used/size*100"` with used=25,size=200 → 12.5; `"-a+b*2"` a=1,b=3 → 5; `"(a+b)*2"` → 8; `"min(a,b)"`, `"max(a,b)"`, `"abs(-a)"`; `"a/b"` b=0 → `ok=false`; missing var → `ok=false`; parse errors: `""`, `"a+"`, `"foo(a)"`, `"a b"`, unknown name not in `allowed`, 201-character input.
- [ ] **Step 2: Write** `FuzzParseFormula`: never panics; if parse succeeds, `Eval` with all vars = 1 never panics.
- [ ] **Step 3: Run** `go test ./internal/custompoll -run Formula` → FAIL.
- [ ] **Step 4: Implement** a hand-written tokenizer and precedence-climbing parser into an AST; `Eval` returns `ok=false` on NaN, ±Inf, missing var, or division by zero. No `eval`, no reflection.
- [ ] **Step 5: Run** `go test ./internal/custompoll -run Formula && go test ./internal/custompoll -fuzz FuzzParseFormula -fuzztime 20s` → PASS.
- [ ] **Step 6: Commit** `feat(custompoll): safe formula parser`.

### Task 4: Definition validation and scope matching

**Files:**
- Create: `internal/custompoll/definition.go`, `internal/custompoll/scope.go`
- Test: `internal/custompoll/definition_test.go`, `internal/custompoll/scope_test.go`

**Interfaces:**
- Consumes: store types (Task 2); `ParseFormula` (Task 3).
- Produces: `type Errors map[string]string` (key = JSON path such as `definition.fields[2].formula`, value = Indonesian message; implements `error`); `Defaults(p *store.Poller)`; `Validate(p store.Poller) Errors` (nil when valid); `Matches(sc store.PollerScope, d store.Device) bool`; `CrossTenant(sc store.PollerScope) bool`; field type constants `TypeGauge, TypeCounter, TypeText, TypeEnum, TypeIP, TypeMAC, TypeTimeticks, TypeSeconds`.

- [ ] **Step 1: Write failing table tests** `TestValidate` with cases (each asserting the exact error key): valid scalar; valid table; key `"Bad Key"` → `key`; interval 59 → `interval_seconds`; scalar with `Table` set → `definition.table`; table field OID not relative (`.1.3.6.1.2.1.1.5.0`) → `definition.fields[0].oid`; duplicate field names → `definition.fields[1].name`; enum type without map → `definition.fields[0].enum`; formula referencing a counter field → `definition.fields[2].formula`; `graph` naming a text field → `definition.graph`; `count` on scalar → `definition.count`; `max_rows` 6000 → `definition.max_rows`; `feeds_clients: "x"` → `definition.feeds_clients`; model glob `"["` → `scope.models`. `TestDefaults`: table → interval 300 and max_rows 2000; scalar → 60.
- [ ] **Step 2: Write failing** `TestMatches`: empty scope → false; `All` → true; vendor match is case-insensitive; model glob `CCR2004*` matches `CCR2004-16G-2S+`; tag match; device id match; `ExcludeTenants` wins over `All`. `TestCrossTenant`: only `DeviceIDs` → false; any of all/vendors/models/tags → true.
- [ ] **Step 3: Run** `go test ./internal/custompoll -run 'Validate|Defaults|Matches|CrossTenant'` → FAIL.
- [ ] **Step 4: Implement.** Scalar field OIDs are absolute numeric (`^\.?\d+(\.\d+)+$`); table field OIDs are relative (`^\.\d+(\.\d+)*$`, at most 3 sub-identifiers) and joined as `Table + OID`. Formula fields have no OID and type `gauge`; non-formula fields need an OID. Model globs use `path.Match` (check pattern validity with `path.Match(pattern, "")`).
- [ ] **Step 5: Run** the same command → PASS.
- [ ] **Step 6: Commit** `feat(custompoll): poller definition validation and scope`.

### Task 5: Value conversion and running pollers

**Files:**
- Create: `internal/custompoll/convert.go`, `internal/custompoll/run.go`
- Test: `internal/custompoll/convert_test.go`, `internal/custompoll/run_test.go`

**Interfaces:**
- Consumes: `snmpx.Client.WalkLimit`, `Value.Type()` (Task 1); store types (Task 2); `ParseFormula` (Task 3).
- Produces: `Convert(f store.PollerField, v snmpx.Value) any` (float64 for gauge/counter/timeticks/seconds, string for text/ip/mac/enum, nil when missing or unconvertible); `type Row struct{ Index string; Values map[string]any }`; `type RunResult struct{ Rows []Row; Truncated bool; Err error; Duration time.Duration }`; `RunBatch(ctx context.Context, c snmpx.Client, ps []store.Poller) []RunResult` (same order as `ps`).

- [ ] **Step 1: Write failing** `TestConvert`: timeticks 12345 → 123.45; ip from 4 raw bytes → `"10.0.0.1"` and from string `"10.0.0.1"` → same; mac from 6 raw bytes → `"aa:bb:cc:00:11:22"`; enum `{"1":"sinkron"}` with 1 → `"sinkron"`, with 3 → `"3"` (Review Focus 5); gauge from `Str("47 C")` → 47; missing → nil.
- [ ] **Step 2: Write failing** `TestRunBatch` with `snmpx.NewFake`:
  - two scalar pollers with 25 OIDs in total → both results filled, and a counting wrapper around the fake proves no `Get` call carried more than 20 OIDs;
  - a table poller joins columns by index, rows sorted by `snmpx.CompareOID`, formula column computed per row;
  - ragged table (index 3 lacks one column) → row 3 present with that field `nil` and formula `nil` (Review Focus 1);
  - `max_rows=2` on a 5-row table → 2 rows, `Truncated=true`;
  - a `Get` error → that result's `Err` set, other results unaffected.
- [ ] **Step 3: Run** `go test ./internal/custompoll -run 'Convert|RunBatch'` → FAIL.
- [ ] **Step 4: Implement.** Scalars from all pollers in the batch are merged into GETs of ≤ 20 OIDs; each table field is one `WalkLimit(Table+OID, MaxRows)`; the batch shares the caller's context (the scheduler sets 30 s).
- [ ] **Step 5: Run** the same command → PASS.
- [ ] **Step 6: Commit** `feat(custompoll): convert SNMP values and run poller batches`.

### Task 6: Samples and caps

**Files:**
- Create: `internal/custompoll/samples.go`
- Test: `internal/custompoll/samples_test.go`

**Interfaces:**
- Consumes: `RunResult` (Task 5); `metrics.Sample`.
- Produces: `type Budget struct{ /* left int */ }`; `NewBudget(n int) *Budget`; `Samples(d store.Device, p store.Poller, r RunResult, at time.Time, b *Budget) (out []metrics.Sample, limited bool)`; `const MaxGraphRows = 200`.

- [ ] **Step 1: Write failing tests:**
  - `TestSamplesNames`: gauge graph field → `gnc_poller_value`, counter → `gnc_poller_counter`, `count` → `gnc_poller_rows`; labels `tenant`, `device`, `poller`=key, `field`, `row`; scalar row `"0"` and no `label` label; table label from `Definition.Label`.
  - `TestSamplesRowCap`: 250 rows → 200 series for the field, `limited=true`, `gnc_poller_rows` value 250.
  - `TestSamplesBudget`: budget 10, 30 candidate series → 10 samples, `limited=true`.
  - `TestSamplesLabelSanitized` (Review Focus 2): label value with `"`, `}`, newline, invalid UTF-8, 100 runes → stored label is valid UTF-8, has no newline, ≤ 64 runes (escaping for the wire stays in `metrics.VM.Write`; assert that `Write`'s existing escape handles `"` and `}` with one extra case in `internal/metrics/vm_test.go`).
  - nil values produce no sample.
- [ ] **Step 2: Run** `go test ./internal/custompoll ./internal/metrics -run 'Samples|Escape'` → FAIL.
- [ ] **Step 3: Implement.** Label text: `snmpx.Sanitize`, replace control characters with spaces, truncate to 64 runes.
- [ ] **Step 4: Run** the same command → PASS.
- [ ] **Step 5: Commit** `feat(custompoll): poller samples with row and series caps`.

### Task 7: Custom-poll scheduler and configuration

**Files:**
- Create: `internal/custompoll/scheduler.go`
- Modify: `internal/config/config.go` (`CustomWorkers int` from `GNC_CUSTOM_WORKERS`, default 8, min 1; `PollerMaxSeries int` from `GNC_POLLER_MAX_SERIES`, default 2000, min 100)
- Test: `internal/custompoll/scheduler_test.go`, `internal/config/config_test.go` (extend)

**Interfaces:**
- Consumes: `poller.DialFunc`, `poller.Writer`; `store.Credentials.Reveal`; Tasks 2–6.
- Produces: `type Outcome struct{ Device store.Device; Poller store.Poller; Result RunResult; At time.Time }`; `type Deps struct{ Store *store.Store; Writer poller.Writer; Dial poller.DialFunc; Log *slog.Logger; Workers, MaxSeries int; Now func() time.Time; Rand func() float64; OnRun func(Outcome) }`; `NewScheduler(d Deps) *Scheduler`; `(*Scheduler).Run(ctx)`; `(*Scheduler).Invalidate()`; `(*Scheduler).RunDevice(ctx, d store.Device, ps []store.Poller) []Outcome`; `(*Scheduler).Tick(ctx)` (one dispatch pass, exported for tests).

- [ ] **Step 1: Write failing tests** (real DB via `testutil.NewDB`, fake dial returning `snmpx.NewFake`, injected `Now`/`Rand`):
  - `TestRunDeviceWrites`: rows saved in `poller_rows`, state saved with `LastOKAt` set, samples handed to a fake writer, `OnRun` called once per poller.
  - `TestRunDeviceLimitedEvent`: series over `MaxSeries` → `poller_state.limited=true` and exactly one `poller_limited` event across two runs.
  - `TestTickSkips`: disabled device, device without credential, device `down` → never dialled.
  - `TestTickOneSessionPerDevice` (Review Focus 3): dial blocks until released; two ticks while the first run is in flight → dial called once; after release, next due tick dials again.
  - `TestJitterWithinTenPercent`: with `Rand` returning 0.999, next due ≤ last + 1.1 × interval.
  - `TestDeviceDeletedMidCycle` (Review Focus 4): device deleted after dispatch → `ReplaceRows` returns `ErrNotFound`, the error is logged, the next tick runs other devices.
  - `TestInvalidatePicksUpNewPoller`: create poller after first tick, call `Invalidate`, next tick schedules it.
- [ ] **Step 2: Run** `go test ./internal/custompoll ./internal/config -run 'RunDevice|Tick|Jitter|Deleted|Invalidate|Config'` → FAIL.
- [ ] **Step 3: Implement.** `Run` calls `Tick` every 5 s. Assignments (enabled pollers × matching active devices) are rebuilt on `Invalidate` or every 5 minutes. First due time is `now + Rand()×interval`; after a run, `last + interval×(1 + 0.1×Rand())`. Due jobs are grouped per device; a device already in flight is skipped this tick. Dial `net.JoinHostPort(d.IP, port)` with the device's own SNMP port (161 when 0) and its credential from `Credentials.Reveal`, 5 s per-request timeout. Each device batch gets `context.WithTimeout(ctx, 30*time.Second)` and a budget of `MaxSeries` minus the series counts the device's other pollers produced on their last run.
- [ ] **Step 4: Run** `make unit` → PASS.
- [ ] **Step 5: Commit** `feat(custompoll): scheduler for custom pollers`.

### Task 8: MIB index

**Files:**
- Create: `internal/mib/mib.go`, `internal/mib/std/*.txt` (IETF modules listed in Global Constraints and their imports), `internal/mib/std/SOURCES.md` (RFC number per file)
- Modify: `go.mod`, `go.sum` (`github.com/sleepinggenius2/gosmi`)
- Test: `internal/mib/mib_test.go`

**Interfaces:**
- Produces: `ModuleName(src string) (string, error)`; `type Index struct{ /* byOID, byName maps */ }`; `Build(user map[string]string) (*Index, map[string]error)`; `func (x *Index) Name(oid string) (string, bool)`; `func (x *Index) OID(name string) (string, bool)`; `type Holder struct{ /* atomic.Pointer[Index] */ }`; `func (h *Holder) Get() *Index`; `func (h *Holder) Rebuild(user map[string]string) map[string]error`.

- [ ] **Step 1: Write failing tests:** `TestModuleName` (`"FOO-MIB DEFINITIONS ::= BEGIN"` → `FOO-MIB`; garbage → error); `TestStdResolve` (`Name(".1.3.6.1.2.1.2.2.1.2.3")` → `"IF-MIB::ifDescr.3"`; `OID("ifDescr")`, `OID("IF-MIB::ifDescr")` → `".1.3.6.1.2.1.2.2.1.2"`; `OID("IF-MIB::ifDescr.3")` → with `.3`); `TestUserModule` (small inline module under `.1.3.6.1.4.1.99999` resolves); `TestBrokenUserModule` (syntax error → error keyed by module, standard names still resolve); `TestHolderRebuild` (Get before and after rebuild returns working indexes).
- [ ] **Step 2: Run** `go test ./internal/mib` → FAIL.
- [ ] **Step 3: Implement.** gosmi keeps global state: serialize `Build` with a package mutex; per build call `gosmi.Init()`, `gosmi.SetFS(gosmi.NamedFS("gnc", <fstest.MapFS of std + user sources>))`, `gosmi.LoadModule` for each module (collect errors), copy every node's numeric OID and qualified name into Go maps, then `gosmi.Exit()`. Name lookup is longest-prefix on numeric OIDs. Take the IETF module texts unmodified from their RFCs (record the RFC per file in `SOURCES.md`).
- [ ] **Step 4: Run** `go test ./internal/mib` → PASS.
- [ ] **Step 5: Commit** `feat(mib): OID name index from IETF and uploaded MIBs`.

### Task 9: Graph queries for pollers

**Files:**
- Modify: `internal/metrics/vm.go`, `internal/api/devices.go` (`deviceGraph` passes `poller` and `field` query params)
- Test: `internal/metrics/vm_test.go`, `internal/api/api_test.go`

**Interfaces:**
- Produces: `metrics.Query` gains `Poller, Field string`; `Kinds` gains `"poller"`, `"poller_counter"`, `"poller_rows"`.

- [ ] **Step 1: Write failing tests:** `TestPromQLPoller` → `gnc_poller_value{tenant="1",device="2",poller="mikrotik.optical",field="rx_dbm"}`; `poller_counter` → `rate(gnc_poller_counter{...}[<win>])`; `poller_rows` → `gnc_poller_rows{tenant,device,poller}`; key `a"}` or field `X` → error (Review Focus 2). API: `GET /devices/{id}/graph?kind=poller&poller=k&field=f` reaches the fake grapher with those values; `poller=a"}` → 400.
- [ ] **Step 2: Run** `go test ./internal/metrics ./internal/api -run 'PromQLPoller|Graph'` → FAIL.
- [ ] **Step 3: Implement** with the key/field regexes from Global Constraints. Series label fallback in `Range`: `descr`, `sensor`, then `label`, then `row`.
- [ ] **Step 4: Run** the same command → PASS.
- [ ] **Step 5: Commit** `feat(metrics): chart queries for custom pollers`.

### Task 10: `poller_value` alert rules

**Files:**
- Modify: `internal/store/rules.go` (`RuleParams` gains `Poller, Field, Op, Value string`, JSON `poller, field, op, value`, omitempty), `internal/alerting/rules.go`, `internal/alerting/engine.go`, `internal/alerting/message.go`
- Test: `internal/alerting/engine_test.go`

**Interfaces:**
- Consumes: `custompoll.Outcome` (Task 7).
- Produces: `alerting.KindPollerValue = "poller_value"`; `func (e *Engine) HandleCustom(ctx context.Context, o custompoll.Outcome)`.

- [ ] **Step 1: Write failing tests:**
  - `TestValidatePollerValue`: needs poller and field; op in `> < >= <= == !=`; text `Value` only with `==`/`!=`; threshold may be 0 or negative.
  - `TestHandleCustomTableRows`: rule `rx_dbm < -25` on a 2-row table, one row below → one alert, subject `poller_value:<dev>:<key>:rx_dbm:<idx>`, title contains the row label; row recovers → resolved.
  - `TestHandleCustomEnumOutsideMap` (Review Focus 5): rule `status != "up"` and value `"3"` → fires.
  - `TestHandleCustomVanishedRowClosesSilently`.
  - `TestHandleCustomRunErrorIsUnknown`: `Result.Err` set → no state change.
  - `TestHandleOutcomeLeavesPollerAlerts`: a health poll for the same device does not close open `poller_value` alerts.
- [ ] **Step 2: Run** `go test ./internal/alerting` → FAIL.
- [ ] **Step 3: Implement.** In `evaluate`, `KindPollerValue` returns `(nil, true)`. `HandleCustom` evaluates only rules with `Params.Poller == o.Poller.Key` that apply to the device, uses `for_seconds` through the existing `apply`, and closes vanished subjects only for those rules. `kindLabel[KindPollerValue] = "NILAI POLLER"`; detail text: `nilai <field> = <value> (batas <op> <threshold|value>)`.
- [ ] **Step 4: Run** `go test ./internal/alerting` → PASS.
- [ ] **Step 5: Commit** `feat(alerting): poller_value rules on custom poller results`.

### Task 11: Poller API

**Files:**
- Create: `internal/api/pollers.go`
- Modify: `internal/api/server.go` (routes; `Server` gains `PollersChanged func()`)
- Test: `internal/api/pollers_test.go`

**Interfaces:**
- Consumes: Tasks 2, 4; `auth` roles.
- Produces routes:
  - Staff: `GET /pollers` → `[]{...store.Poller, assigned int, errors int}`; `POST /pollers`; `PATCH /pollers/{id}`; `DELETE /pollers/{id}`; `POST /pollers/{id}/copy`.
  - Viewers: `GET /devices/{id}/pollers` → `[]DevicePoller{Key, Name, Kind, Label string; Fields []DeviceField}` with `DeviceField{Name, Type, Unit string; Graph bool; EnumLabels []string}`; `GET /devices/{id}/poller-rows` → `[]{key, name, kind, fields []DeviceField, rows []PollerRow, updated_at, limited bool, error string}`; `GET /pollers/available?tenant=<id>` → `[]DevicePoller` for pollers matching at least one device of that tenant.

- [ ] **Step 1: Write failing tests:**
  - `TestPollerPermissions`: tenant_admin and tenant_viewer get 403 on every staff route; noc creating with `vendors` → 403; noc with `device_ids` in its tenant → 201; noc with a device of another tenant → 403; platform_admin with `all` → 201.
  - `TestPollerValidationErrors`: bad formula → 400 with body `{"error": ..., "fields": {"definition.fields[1].formula": ...}}`.
  - `TestBuiltinPollerPatch`: changing anything but `enabled` → 409; `{"enabled": false}` → 200 and its rows are gone.
  - `TestPollerCopy`: copy of `k` → key `k-salinan` (then `k-salinan-2`), name suffixed ` (salinan)`, `builtin=false`, `enabled=false`.
  - `TestTenantSeesNoDefinition`: `GET /devices/{id}/pollers` and `/poller-rows` as tenant_viewer contain no `oid`, `mib`, `definition`, `table` keys anywhere in the JSON; `error` is empty for tenants and present for staff.
  - `TestPollerAudit`: create/update/delete/copy each add one audit entry with the matching action.
  - `TestPollersChangedHook`: create/update/delete/copy call `PollersChanged`.
- [ ] **Step 2: Run** `go test ./internal/api -run Poller` → FAIL.
- [ ] **Step 3: Implement.** Before validating, call `custompoll.Defaults`. NOC rule: reject when `custompoll.CrossTenant(scope)` or any `device_ids` entry is outside the NOC scope, for create and for both the old and new scope on update/delete. `PATCH` on builtin compares the body against the stored row (excluding `enabled`). `assigned` counts devices in the caller's scope matching the scope.
- [ ] **Step 4: Run** `make unit` → PASS.
- [ ] **Step 5: Commit** `feat(api): poller management and device poller views`.

### Task 12: SNMP walk, Uji, and MIB API

**Files:**
- Create: `internal/api/probe.go` (walk, test, limiter), `internal/api/mibs.go`
- Modify: `internal/api/server.go` (routes; `Server` gains `SNMP func(ctx context.Context, d store.Device) (snmpx.Client, error)` and `MIB *mib.Holder`; `apiGuard` allows 3 MiB bodies for `POST /api/v1/mibs`)
- Test: `internal/api/probe_test.go`, `internal/api/mibs_test.go`

**Interfaces:**
- Produces routes: `POST /devices/{id}/snmp/walk` `{oid, max_rows}` → `{rows: [{oid, name, type, value}], truncated, duration_ms}`; `POST /pollers/test` `{kind, definition, device_id}` → `{rows: [{idx, values}], truncated, errors: {field: msg}, duration_ms}`; `GET /mibs`; `POST /mibs` `{filename, source}`; `DELETE /mibs/{id}`; `GET /mibs/resolve?q=` → `{oid, name}`.

- [ ] **Step 1: Write failing tests** (Server.SNMP returns `snmpx.NewFake`):
  - `TestWalk`: rows carry `name` from the MIB holder (`IF-MIB::ifDescr.1`) and `type`; `max_rows` 6000 → 400; tenant_admin → 403; noc on unassigned tenant device → 404; audit `snmp.walk` with device and OID.
  - `TestWalkBusyAndRate`: a walk held open by a blocking fake → second walk on the same device 409; 11th walk in a minute by one user → 429.
  - `TestPollerTest`: returns ≤ 20 rows for a 30-row table; invalid definition → 400 with field errors; audit `poller.test`.
  - `TestMibs`: platform_admin upload → module from source, holder resolves a name from it; noc upload → 403; 2.5 MB source → 413 or 400 with message; delete → name no longer resolves; `GET /mibs/resolve?q=ifDescr` → OID, unknown → 404.
- [ ] **Step 2: Run** `go test ./internal/api -run 'Walk|PollerTest|Mibs'` → FAIL.
- [ ] **Step 3: Implement.** Limiter: per-device in-flight set (409) and per-user sliding window of 10 per minute (429); walk and Uji share it. Each probe uses `context.WithTimeout(r.Context(), 30*time.Second)`. Upload rebuilds the holder from `Mibs.Sources`; per-module build errors are returned as 400 with the parser message.
- [ ] **Step 4: Run** `make unit` → PASS.
- [ ] **Step 5: Commit** `feat(api): SNMP walk, poller test and MIB management`.

### Task 13: Wiring, demo data, integration test

**Files:**
- Modify: `cmd/gncnms/main.go`, `scripts/gen-snmprec.py`, `testdata/snmprec/mikrotik.snmprec` (regenerated), `scripts/dev-seed.py`
- Create: `internal/custompoll/snmpsim_test.go` (build tag `integration`)

**Interfaces:**
- Consumes: everything above.

- [ ] **Step 1: Wire** in `main.go`: build `mib.Holder` from `Mibs.Sources` at start (log per-module errors); create the custom-poll scheduler with `CustomWorkers`, `PollerMaxSeries`, `OnRun: func(o) { engine.HandleCustom(ctx, o) }`; `go csched.Run(ctx)`; set `Server.SNMP` (reveal credential, `snmpx.Dial` on device IP and SNMP port, 5 s timeout), `Server.MIB`, `Server.PollersChanged: csched.Invalidate`.
- [ ] **Step 2: Extend the MikroTik simulator data** in `gen-snmprec.py`: `mtxrDHCPLeaseCount` `.1.3.6.1.4.1.14988.1.1.6.1.0` Gauge32 17; `mtxrOpticalTable` entry `.1.3.6.1.4.1.14988.1.1.19.1.1` for indexes 1 and 2 with Name (`.2`, `sfp-sfpplus1`, `sfp-sfpplus2`), Temperature (`.6`, wave around 41), TxPower (`.9`, wave around -2100), RxPower (`.10`, index 1 wave around -7400 with amplitude 200, index 2 constant -26500 so the demo alert is deterministic). Regenerate the file.
- [ ] **Step 3: Write the integration test** `TestSnmpsimPollers`: scalar poller on the lease count returns 17; table poller `optical` with fields name (text), rx (gauge, hidden), `rx_dbm` (formula `rx/1000`, graph) returns 2 rows with `rx_dbm` ≈ -7.4 and ≈ -26.5. Mirror the skip/launch pattern of `internal/poller/snmpsim_test.go`.
- [ ] **Step 4: Run** `make integration` → PASS (both snmpsim tests).
- [ ] **Step 5: Seed demo pollers** in `dev-seed.py` through the API as the platform admin: `demo.dhcp_leases` "Lease DHCP" (vendors MikroTik) and `demo.optical` "Optik SFP" (vendors MikroTik, `label: name`, graph `rx_dbm`), both with interval 60 so demo data appears quickly, plus one rule `poller_value` "Sinyal SFP lemah" (`rx_dbm < -25`, `for_seconds` 0) for the demo tenant owning the MikroTik.
- [ ] **Step 6: Run** `scripts/dev-stack.sh` then `curl` as admin `GET /api/v1/devices/<mikrotik>/poller-rows` after 2 minutes → two optical rows; the open alerts list contains "Sinyal SFP lemah" for `sfp-sfpplus2`. Stop the stack with `scripts/dev-stack.sh stop`.
- [ ] **Step 7: Commit** `feat: run custom pollers in the server, demo data and snmpsim test`.

### Task 14: Web: poller admin page

**Files:**
- Create: `web/src/pages/Pollers.tsx`, `web/src/components/PollerForm.tsx`, `web/src/components/pollerData.ts`, `web/src/components/pollerData.test.mjs`
- Modify: `web/src/api.ts` (types `PollerField`, `PollerDefinition`, `PollerScope`, `Poller`, `DevicePoller`, `DeviceField`, `PollerRowsView`, `WalkRow`, `Mib`, `TestResult`), `web/src/main.tsx` (route `/pollers`), `web/src/components/Layout.tsx` (admin group item `/pollers`, key `nav.pollers`, shown to `platform_admin` and `noc`), `web/src/i18n/id.ts`, `web/src/i18n/en.ts`

**Interfaces:**
- Produces (`pollerData.ts`): `emptyDraft(kind: "scalar" | "table"): PollerDraft`; `toPayload(d: PollerDraft): Partial<Poller>`; `fromPoller(p: Poller): PollerDraft`; `fieldError(errors: Record<string, string>, path: string): string | undefined`; `scopeSummary(s: PollerScope, t: (k) => string): string`.

- [ ] **Step 1: Write failing node tests** in `pollerData.test.mjs`: `emptyDraft("table")` has interval 300 and max_rows 2000; `toPayload` drops empty enum maps and trims names; `fromPoller(toPayload(x))` round-trips; `fieldError` finds `definition.fields[1].formula`; `scopeSummary` renders "Semua MikroTik"-style text for vendors, "3 perangkat" for device ids, and the empty-scope text "Belum dipasang".
- [ ] **Step 2: Run** `cd web && npm test` → FAIL.
- [ ] **Step 3: Implement** `pollerData.ts`, then the page: `Tabs` "Poller" and "MIB". Poller tab: table with Nama, Sumber (OID or "tabel, N kolom"), Dipasang ke (`scopeSummary` + assigned count), Status (aktif/nonaktif, "bawaan", error count). Form (`PollerForm`): name, key, kind, entry OID (accepts a MIB name; resolves via `/mibs/resolve` on blur), field rows (name, OID, type, unit, enum editor for enum, formula, graph checkbox, label radio), interval, max rows, scope editor (cross-tenant fields hidden for `noc`), "Uji di perangkat" with a device picker and a result table, inline field errors from the 400 body. Builtin rows: read-only form, "Salin dan ubah" and an aktif switch. MIB tab: list (module, file, size, uploaded) with upload (file input read as text, platform_admin only) and delete.
- [ ] **Step 4: Run** `cd web && npm test && npm run typecheck` → PASS.
- [ ] **Step 5: Commit** `feat(web): SNMP poller admin page`.

### Task 15: Web: device page (graphs, Tabel tab, SNMP walk)

**Files:**
- Modify: `web/src/components/Metrics.tsx`, `web/src/components/Chart.tsx`, `web/src/pages/DeviceDetail.tsx`, `web/src/components/pollerData.ts`, `web/src/components/pollerData.test.mjs`, i18n files
- Create: `web/src/components/PollerTables.tsx`, `web/src/components/WalkPanel.tsx`

**Interfaces:**
- Consumes: `GET /devices/{id}/pollers`, `/poller-rows`, `/snmp/walk` (Tasks 11, 12).
- Produces: `type MetricItem = { id: string; label: string; params: Record<string, string>; unit?: string }`; `metricItems(builtin: string[], pollers: DevicePoller[], t): MetricItem[]` in `pollerData.ts`; `Chart` gains optional `params?: Record<string, string>`; `Metrics` takes `items: MetricItem[]` instead of `kinds`.

- [ ] **Step 1: Write failing node tests:** `metricItems` keeps built-in kinds first with params `{kind}`, then one item per poller graph field with params `{kind: "poller" | "poller_counter", poller, field}` and label `"<poller name>: <field>"`, plus `{kind: "poller_rows", poller}` labelled `"<poller name>: jumlah baris"` for pollers with `count`; ids are unique.
- [ ] **Step 2: Run** `cd web && npm test` → FAIL.
- [ ] **Step 3: Implement.** Grafik tab builds items with `metricItems`. New tab `tables` labelled "Tabel" (shown when `/poller-rows` is non-empty) renders `PollerTables`: one block per poller with its name, "diperbarui <waktu>", a "dibatasi" tag when `limited`, staff-only error line, and a table whose columns are the non-hidden fields (enum/text as text, numbers via `fmtNum` with unit). `WalkPanel` (button "SNMP walk" in the device header, staff only): OID input, max rows, result table (OID, nama, tipe, nilai), and "Buat poller dari baris ini" that navigates to `/pollers?new=1&oid=<oid>`; `PollerForm` reads that query to prefill.
- [ ] **Step 4: Run** `cd web && npm test && npm run typecheck && npm run build` → PASS.
- [ ] **Step 5: Commit** `feat(web): poller graphs, Tabel tab and SNMP walk on the device page`.

### Task 16: Web: `poller_value` rules

**Files:**
- Modify: `web/src/pages/Rules.tsx`, `web/src/api.ts` (`RuleParams` gains `poller?`, `field?`, `op?`, `value?`), i18n files

- [ ] **Step 1: Implement.** Kind list gains `poller_value` ("Nilai poller"). When chosen: poller select from `GET /pollers/available?tenant=<tenant>`, field select (graph fields and enum fields of that poller), operator select, and either a number input or, for enum fields, a select of `enum_labels` restricted to `==`/`!=`. The threshold column shows `<field> <op> <value>` for this kind. Payload sends `params.poller/field/op` and `threshold` or `value`.
- [ ] **Step 2: Run** `cd web && npm run typecheck && npm test` → PASS.
- [ ] **Step 3: Commit** `feat(web): alert rules on poller values`.

### Task 17: Docs, smoke test, final verification

**Files:**
- Modify: `DESIGN.md` (components: poller form field rows, Tabel blocks, walk panel; changelog entry), `scripts/ui-smoke.mjs`, `README.md` (env vars `GNC_CUSTOM_WORKERS`, `GNC_POLLER_MAX_SERIES`)

- [ ] **Step 1: Extend the smoke test** (poll the Tabel tab for up to 90 s, since the first run lands within one interval): as the platform admin, `/pollers` lists "Lease DHCP" and "Optik SFP"; the MikroTik device page Grafik list contains "Lease DHCP"; the Tabel tab shows rows `sfp-sfpplus1` and `sfp-sfpplus2`; as a tenant viewer, the device page has no "SNMP walk" button and `/pollers` is not in the menu.
- [ ] **Step 2: Run** the slop checks from `DESIGN.md` on new UI strings (no uppercase labels, no middot/arrow/em-dash, no emoji) → clean.
- [ ] **Step 3: Run** `make test` → exit 0; `make smoke` → `ui smoke ok`.
- [ ] **Step 4: Commit** `docs: poller UI components; smoke covers custom pollers`.
