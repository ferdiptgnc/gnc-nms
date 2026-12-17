# GNC NMS MVP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A runnable multi-tenant network monitoring MVP: inventory + discovery, 60 s ICMP/SNMP polling with vendor drivers (Cisco, MikroTik, Ruijie, FortiGate, Aruba), interactive graphs, false-alert-resistant alerting with Telegram/WhatsApp/email/webhook, and an Indonesian-first web UI.

**Architecture:** One Go binary `gncnms` (subcommands `server`, `migrate`) holding the REST API, embedded web UI, scheduler, embedded collector, status state machine, alert engine and notifiers. PostgreSQL 16 holds relational data; VictoriaMetrics holds metrics labelled by `tenant`. React + TypeScript + Vite frontend is built to `web/dist` and embedded with `go:embed`.

**Tech Stack:** Go 1.24, gosnmp, pro-bing, pgx/v5 (pgxpool), chi/v5, x/crypto/bcrypt; PostgreSQL 16; VictoriaMetrics single-node; React 18 + TypeScript + Vite + react-router + uPlot; snmpsim (tests only); Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-17-gnc-nms-design.md`

## Global Constraints

- Go module path `gncnms`; single binary `cmd/gncnms`.
- Every tenant-owned table has `tenant_id`; every store method takes a `store.Scope`; cross-tenant access returns `store.ErrNotFound` → HTTP 404.
- Clients never send PromQL; the server builds queries and always injects `tenant="<id>"`.
- Polling interval default 60 s; per-device timeout 20 s; worker pool default 64.
- DOWN after 3 consecutive failed cycles (configurable per tenant); FLAPPING after more than 4 status changes in 15 min, released after 15 min stable.
- Device is UP if ICMP **or** SNMP answers.
- Metric names exactly as spec §8: `gnc_if_in_octets_total`, `gnc_if_out_octets_total`, `gnc_if_in_errors_total`, `gnc_if_out_errors_total`, `gnc_if_oper_up`, `gnc_cpu_percent`, `gnc_mem_used_percent`, `gnc_temperature_celsius`, `gnc_voltage_volts`, `gnc_sessions`, `gnc_uptime_seconds`, `gnc_poll_duration_ms`, `gnc_icmp_rtt_ms`, `gnc_icmp_loss_ratio`. Labels: `tenant`, `device`, plus `ifindex` / `sensor`.
- Secrets (SNMP communities, v3 keys, channel configs) encrypted with AES-256-GCM using `GNC_SECRET_KEY` (32 bytes, base64).
- UI default locale `id`, alternative `en`; all user-facing strings go through the i18n dictionary; times shown in `Asia/Jakarta` (WIB) by default, stored UTC.
- Env config: `GNC_DATABASE_URL`, `GNC_VM_URL`, `GNC_SECRET_KEY`, `GNC_LISTEN` (default `:8080`), `GNC_ADMIN_EMAIL`, `GNC_ADMIN_PASSWORD`, `GNC_POLL_INTERVAL` (default `60s`), `GNC_POLL_WORKERS` (default `64`).
- No LibreNMS code is copied; only vendor OIDs (facts) listed in the spec.

## Review Focus

1. **Device without 64-bit counters (no ifXTable, e.g. old/SNMPv1 gear):** traffic must still graph using 32-bit `ifInOctets/ifOutOctets` → test `TestInterfacesFallback32Bit` in Task 4.
2. **ICMP blocked but SNMP answers (common on FortiGate WAN) or SNMP wrong community but ping OK:** device must be UP, with a `status_reason` saying which check failed → test `TestUpWhenOnlyOneProbeAnswers` in Task 6.
3. **Huge or invalid CIDR in discovery (`10.0.0.0/8`, `abc`):** reject larger than /20 (4096 addresses) and invalid input with a clear 400, never start a scan → test `TestDiscoveryRejectsLargeCIDR` in Task 8.
4. **A notification channel that hangs or errors (Telegram unreachable):** other channels and the alert engine keep working; failure recorded on the alert event log → test `TestNotifierChannelFailureIsolated` in Task 9.
5. **SNMP strings that are not valid UTF-8 or contain markup (ifAlias, sysDescr):** stored as valid UTF-8 (invalid bytes replaced), rendered as text not HTML → test `TestSanitizeOctetString` in Task 4 (React escaping covers rendering).

---

## File Structure

```
cmd/gncnms/main.go                 subcommands: server, migrate
internal/config/config.go          env → Config
internal/secret/box.go             AES-256-GCM Seal/Open
internal/db/db.go                  pgxpool connect
internal/db/migrate.go             embedded SQL migrations runner
internal/db/migrations/0001_init.sql
internal/store/scope.go            Scope, ErrNotFound
internal/store/{tenants,users,sessions,credentials,devices,ports,sensors,events,rules,alerts,channels,discovery}.go
internal/auth/{password,session,middleware}.go
internal/snmpx/client.go           Client interface over gosnmp + Sanitize
internal/vendor/{detect,driver,cisco,mikrotik,ruijie,fortigate,aruba,generic}.go
internal/poller/{icmp,interfaces,poll,scheduler}.go
internal/metrics/vm.go             Writer + Querier for VictoriaMetrics
internal/status/machine.go         confirm-down, reboot, flapping, dependency
internal/alerting/{engine,rules,message}.go
internal/notify/{notifier,telegram,whatsapp,email,webhook}.go
internal/discovery/scan.go
internal/api/{router,auth,tenants,users,devices,graphs,alerts,rules,channels,credentials,discovery,sse,static}.go
internal/testutil/pg.go            per-test database helper
web/                               Vite React TS app
testdata/snmprec/*.snmprec         simulator data for 5 vendors
scripts/dev-db.sh                  start a local PostgreSQL cluster for tests
scripts/dev-stack.sh               local PG + VictoriaMetrics + snmpsim + server
deploy/Dockerfile, deploy/docker-compose.yml
README.md                          Indonesian quick start
```

---

### Task 1: Module scaffold, config, secret box

**Files:**
- Create: `go.mod`, `cmd/gncnms/main.go`, `internal/config/config.go`, `internal/secret/box.go`
- Test: `internal/config/config_test.go`, `internal/secret/box_test.go`

**Interfaces:**
- Produces: `config.Load() (config.Config, error)` with fields `DatabaseURL, VMURL, Listen string; SecretKey []byte; AdminEmail, AdminPassword string; PollInterval time.Duration; PollWorkers int`.
- Produces: `secret.New(key []byte) (*secret.Box, error)`, `(*Box).Seal(plain []byte) (string, error)` (base64 of nonce‖ciphertext), `(*Box).Open(s string) ([]byte, error)`.

- [ ] **Step 1: Write failing tests**
  - `TestLoadDefaults`: with only `GNC_DATABASE_URL`, `GNC_SECRET_KEY` set → `Listen == ":8080"`, `PollInterval == 60*time.Second`, `PollWorkers == 64`.
  - `TestLoadRejectsShortKey`: key decoding to 16 bytes → error.
  - `TestBoxRoundTrip`: `Open(Seal("public"))` == `"public"`; two Seals of same input differ.
  - `TestBoxTamper`: flipping one byte of sealed data → `Open` errors.
- [ ] **Step 2: Run `go test ./internal/...` — expect FAIL (undefined).**
- [ ] **Step 3: Implement** config with `os.LookupEnv`; Box with `crypto/aes` + `cipher.NewGCM`, 12-byte random nonce.
- [ ] **Step 4: Run `go test ./internal/config ./internal/secret` — expect PASS.**
- [ ] **Step 5: Commit** `feat: module scaffold, config and secret box`.

### Task 2: Database, migrations, scoped stores

**Files:**
- Create: `internal/db/db.go`, `internal/db/migrate.go`, `internal/db/migrations/0001_init.sql`, `internal/store/*.go`, `internal/testutil/pg.go`, `scripts/dev-db.sh`
- Test: `internal/store/isolation_test.go`, `internal/db/migrate_test.go`

**Interfaces:**
- Produces: `db.Connect(ctx, url) (*pgxpool.Pool, error)`, `db.Migrate(ctx, pool) error` (idempotent, records versions in `schema_migrations`).
- Produces: `store.Scope{All bool; TenantIDs []int64}` with `Scope.Allows(tenantID int64) bool`; `store.ErrNotFound`.
- Produces: `store.New(pool *pgxpool.Pool, box *secret.Box) *store.Store` exposing methods per entity, each taking `(ctx, scope, ...)`. Exact entity structs follow spec §7 (`Tenant, User, Credential, Device, Port, Sensor, Event, Rule, Alert, Channel, DiscoveryJob`). Key methods used later:
  - `Devices.List(ctx, sc, DeviceFilter) ([]Device, error)`, `Devices.Get(ctx, sc, id)`, `Devices.Create(ctx, sc, Device)`, `Devices.Update...`, `Devices.Delete`, `Devices.AllActive(ctx) ([]Device, error)` (poller only, unscoped), `Devices.SaveStatus(ctx, id, StatusUpdate)`.
  - `Ports.Upsert(ctx, deviceID, tenantID, []Port)`, `Ports.ListByDevice(ctx, sc, deviceID)`.
  - `Sensors.Upsert`, `Sensors.ListByDevice`.
  - `Credentials.Create/List/Get/Delete` (secrets sealed in store, opened only by `Credentials.Reveal(ctx, id) (snmpx.Auth, error)` for the poller).
- `testutil.NewDB(t) *pgxpool.Pool`: creates a fresh database `gnc_test_<rand>` on `GNC_TEST_PG` (default `postgres://postgres@127.0.0.1:5433/postgres?sslmode=disable`), migrates, drops on cleanup; skips the test if PG unreachable.

- [ ] **Step 1: `scripts/dev-db.sh`** — `initdb` into `.dev/pg` with `/usr/lib/postgresql/16/bin`, start on port 5433, trust auth. Run it; expect `pg_isready` OK.
- [ ] **Step 2: Write failing tests**
  - `TestMigrateIdempotent`: run `Migrate` twice → no error, `schema_migrations` has 1 row.
  - `TestDeviceIsolation`: tenants A,B; device in A; `Get` with scope B → `ErrNotFound`; `List` with scope B → empty; `Delete` with scope B → `ErrNotFound` and device still exists; scope `All` sees it.
  - `TestCredentialSecretsEncrypted`: create credential community `public`; raw `SELECT community_enc` ≠ `public`; `Reveal` returns `public`.
  - `TestPortsUpsertReplaces`: upsert ifIndex 1,2 then 2,3 → rows 2,3 only (ifIndex 1 deleted).
- [ ] **Step 3: Run `go test ./internal/store ./internal/db` — expect FAIL.**
- [ ] **Step 4: Implement** schema (all spec §7 tables + `sessions(token_hash, user_id, expires_at)`, `api_tokens`), `ON DELETE CASCADE` from tenant; stores with `WHERE tenant_id = ANY($n)` unless `All`.
- [ ] **Step 5: Run tests — expect PASS. Commit** `feat: schema, migrations and tenant-scoped stores`.

### Task 3: Authentication and RBAC

**Files:**
- Create: `internal/auth/password.go`, `internal/auth/session.go`, `internal/auth/middleware.go`
- Test: `internal/auth/auth_test.go`

**Interfaces:**
- Produces: roles `auth.RolePlatformAdmin="platform_admin"`, `RoleNOC="noc"`, `RoleTenantAdmin="tenant_admin"`, `RoleTenantViewer="tenant_viewer"`.
- Produces: `auth.HashPassword(string) (string, error)`, `auth.CheckPassword(hash, pw string) bool`.
- Produces: `auth.Sessions.Create(ctx, userID) (token string, err)`, `Sessions.Lookup(ctx, token) (store.User, error)`, `Sessions.Delete`. Token: 32 random bytes base64url; DB stores SHA-256. Expiry 7 days.
- Produces: middleware `auth.Require(next http.Handler) http.Handler` reading cookie `gnc_session` or `Authorization: Bearer <api token>`; `auth.FromContext(ctx) (Principal, bool)` with `Principal{User store.User; Scope store.Scope}`; `auth.CanWrite(p, tenantID) bool` (platform_admin always; tenant_admin for own tenant; noc and viewer false for config writes, noc true for ack).
- Scope rule: platform_admin → `All`; noc → assigned `user_tenants`; tenant roles → own `tenant_id`.

- [ ] **Step 1: Failing tests** `TestPasswordHashCheck`, `TestSessionLifecycle` (create → lookup ok → delete → lookup fails), `TestExpiredSession`, `TestScopeByRole` (each role yields expected Scope), `TestCanWrite` table test.
- [ ] **Step 2: Run — FAIL. Step 3: Implement (bcrypt cost 12). Step 4: Run — PASS. Step 5: Commit** `feat: auth, sessions and RBAC`.

### Task 4: SNMP client, vendor detection and drivers

**Files:**
- Create: `internal/snmpx/client.go`, `internal/vendor/*.go`, `internal/poller/interfaces.go`
- Test: `internal/snmpx/sanitize_test.go`, `internal/vendor/detect_test.go`, `internal/vendor/drivers_test.go`, `internal/poller/interfaces_test.go`

**Interfaces:**
- Produces: `snmpx.Auth{Version string /* "1","2c","3" */; Community string; User, AuthProto, AuthPass, PrivProto, PrivPass string}`.
- Produces: `snmpx.Client` interface `{ Get(ctx, oids ...string) (map[string]snmpx.Value, error); Walk(ctx, root string) ([]snmpx.PDU, error); Close() error }`; `snmpx.Dial(host string, a snmpx.Auth, timeout time.Duration) (snmpx.Client, error)`; `snmpx.Value` with `.Int() (int64, bool)`, `.Uint() (uint64, bool)`, `.String() string`; `snmpx.Sanitize([]byte) string`; `snmpx.Fake` (map-backed Client for tests).
- Produces: `vendor.Identity{Vendor, OS, Model, Version, Serial string}`; `vendor.Detect(sysObjectID, sysDescr string) vendor.Driver`; `vendor.Driver` interface `{ Name() string; Identify(ctx, c snmpx.Client, sys System) Identity; Health(ctx, c snmpx.Client) []Reading }`; `vendor.Reading{Kind string /* cpu|memory|temperature|voltage|sessions */; Index, Descr, Unit string; Value float64}` where memory Value is used-percent.
- Produces: `poller.ReadInterfaces(ctx, c snmpx.Client) ([]poller.IfStat, error)` with `IfStat{Index int; Name, Alias, Descr, MAC string; Type int; SpeedBps uint64; Admin, Oper int; InOctets, OutOctets, InErrors, OutErrors, InDiscards, OutDiscards uint64; HC bool}`.

- [ ] **Step 1: Failing tests**
  - `TestSanitizeOctetString`: `[]byte{0x66,0xff,0x6f}` → `"f\uFFFDo"`; `"<b>x</b>"` unchanged (escaping is the UI's job).
  - `TestDetect` table: `.1.3.6.1.4.1.9.1.1745` + "Cisco IOS XE Software" → `cisco`/`iosxe`; "Cisco NX-OS" → `nxos`; `.1.3.6.1.4.1.14988.1` → `mikrotik`/`routeros`; `.1.3.6.1.4.1.4881.1.1.10.1.1` → `ruijie`; `.1.3.6.1.4.1.12356.101.1.1` → `fortinet`/`fortios`; `.1.3.6.1.4.1.14823.1.1.1` → `aruba`/`arubaos`; `.1.3.6.1.4.1.14823.1.2.1` → `aruba`/`aruba-instant`; `.1.3.6.1.4.1.47196.4.1.1.1.1` → `aruba`/`arubaos-cx`; `.1.3.6.1.4.1.8072.3.2.10` → `generic`.
  - Driver tests with `snmpx.Fake` using the spec §8 OIDs: Cisco CPU 23 → cpu 23, mem used 300/free 700 → 30%, temp 41; MikroTik gauge unit 1 value 45 → temperature 45, unit 3 value 243 → voltage 24.3, hrProcessorLoad 10 & 30 → cpu readings per core; Ruijie size 1000/used 250 → 25%; FortiGate cpu 12, mem 40, sessions 1234; Aruba CX temp 38500 → 38.5.
  - `TestInterfacesFallback32Bit`: Fake with ifTable only (no ifXTable) → `HC == false`, `InOctets` from ifInOctets, name from ifDescr.
  - `TestInterfacesHC`: with ifXTable → HC octets, `Name` = ifName, `SpeedBps` = ifHighSpeed×1e6 when ifSpeed is 4294967295.
- [ ] **Step 2: Run — FAIL. Step 3: Implement** (detection by longest matching sysObjectID prefix, Cisco OS split by sysDescr; generic driver uses HOST-RESOURCES `hrProcessorLoad` and `hrStorage` type `hrStorageRam`). **Step 4: Run — PASS. Step 5: Commit** `feat: SNMP client, vendor detection and drivers`.

### Task 5: VictoriaMetrics writer and querier

**Files:**
- Create: `internal/metrics/vm.go`
- Test: `internal/metrics/vm_test.go`

**Interfaces:**
- Produces: `metrics.Sample{Name string; Labels map[string]string; Value float64; TS time.Time}`; `metrics.NewVM(baseURL string) *metrics.VM`; `(*VM).Write(ctx, []Sample) error` (POST Prometheus exposition text with ms timestamps to `/api/v1/import/prometheus`); `(*VM).Range(ctx, q metrics.Query) ([]metrics.Series, error)`; `metrics.Query{TenantID, DeviceID int64; Kind string; IfIndex int; Start, End time.Time; Step time.Duration}`; `metrics.Series{Label string; Points [][2]float64}`.
- Query kinds (server-built PromQL, tenant injected): `traffic` (rate in/out ×8 → bps, two series), `errors`, `cpu`, `memory`, `temperature`, `voltage`, `sessions`, `rtt`, `loss`, `poll`.
- Produces: `metrics.BuildPromQL(q Query) (string, error)` (exported for tests).

- [ ] **Step 1: Failing tests** `TestWriteFormat` (httptest server captures body: `gnc_cpu_percent{device="5",sensor="0",tenant="2"} 23 1700000000000`, labels sorted, values escaped); `TestBuildPromQLInjectsTenant` (every kind contains `tenant="2"` and `device="5"`; unknown kind → error); `TestRangeParses` (fake `query_range` matrix JSON → Series with points).
- [ ] **Step 2: FAIL. Step 3: Implement. Step 4: PASS. Step 5: Commit** `feat: VictoriaMetrics writer and querier`.

### Task 6: Device status state machine

**Files:**
- Create: `internal/status/machine.go`
- Test: `internal/status/machine_test.go`

**Interfaces:**
- Produces: statuses `status.Up="up"`, `Warning="warning"`, `Down="down"`, `Flapping="flapping"`, `Unreachable="unreachable"`, `Unknown="unknown"`.
- Produces: `status.State{Status string; FailStreak int; Changes []time.Time; LastUptime uint64; StableSince time.Time}`; `status.Observation{At time.Time; ICMPOK, SNMPOK bool; Uptime uint64; ParentDown bool}`; `status.Config{DownAfter int /*3*/; FlapChanges int /*4*/; FlapWindow, FlapCalm time.Duration /*15m*/}`; `status.Next(cfg Config, prev State, ob Observation) (State, []status.Event)`; `status.Event{Kind string /* became_up|became_down|became_warning|flapping_start|flapping_end|rebooted|unreachable */; Reason string}`.

- [ ] **Step 1: Failing tests** `TestConfirmDown` (fail ×2 → warning, ×3 → down + one `became_down`); `TestRecoverEmitsUp`; `TestUpWhenOnlyOneProbeAnswers` (ICMP fail + SNMP ok → up, reason mentions ICMP; and vice versa); `TestRebootDetected` (uptime 5000 then 30 → `rebooted`, stays up); `TestFlapping` (5 transitions in 10 min → `flapping_start`, no further became_* events until 15 min stable → `flapping_end`); `TestParentDownGivesUnreachable` (failures with ParentDown → unreachable, no `became_down`).
- [ ] **Step 2: FAIL. Step 3: Implement as a pure function. Step 4: PASS. Step 5: Commit** `feat: false-alert-resistant status machine`.

### Task 7: Poller and scheduler

**Files:**
- Create: `internal/poller/icmp.go`, `internal/poller/poll.go`, `internal/poller/scheduler.go`, `testdata/snmprec/{cisco,mikrotik,ruijie,fortigate,aruba}.snmprec`
- Test: `internal/poller/poll_test.go`, `internal/poller/scheduler_test.go`, `internal/poller/snmpsim_test.go` (build tag `integration`)

**Interfaces:**
- Consumes: Task 2 stores, Task 4 drivers, Task 5 Writer, Task 6 `status.Next`.
- Produces: `poller.Pinger` interface `{ Ping(ctx, host string, count int) (rttMs float64, loss float64, err error) }` + `poller.NewICMP()`.
- Produces: `poller.Result{DeviceID, TenantID int64; At time.Time; ICMPOK, SNMPOK bool; RTTms, Loss float64; Sys System; Identity vendor.Identity; Ifaces []IfStat; Readings []vendor.Reading; Duration time.Duration; Err string}`; `poller.PollDevice(ctx, d store.Device, auth snmpx.Auth, dial DialFunc, ping Pinger) Result`; `poller.Samples(r Result) []metrics.Sample`.
- Produces: `poller.Scheduler{...}` with `NewScheduler(deps Deps, interval time.Duration, workers int) *Scheduler`, `Run(ctx)`, `PollNow(ctx, deviceID int64) (Result, error)`, and `OnResult func(Result)` hook (alert engine and SSE subscribe). A cycle that starts later than `interval` after the previous for that device records event `poll_late`.

- [ ] **Step 1: Failing tests** `TestPollDeviceFake` (Fake SNMP + fake pinger → Result with identity, ifaces, readings; `Samples` contains `gnc_if_in_octets_total` with `ifindex` label and `gnc_icmp_rtt_ms`); `TestSchedulerConcurrency` (100 devices, fake poll sleeping 50 ms, 20 workers, one cycle finishes < 1 s); `TestSchedulerPersists` (after a cycle the device row has status, vendor, `last_polled_at`, ports and sensors upserted).
- [ ] **Step 2: FAIL. Step 3: Implement**; status persistence goes through `status.Next` and `Devices.SaveStatus`; events stored via `Events.Add`.
- [ ] **Step 4: Unit tests PASS.** Then install snmpsim (`pip install snmpsim-lextudio`), write the five `.snmprec` files (sysObjectID/sysDescr from Task 4 table, 4 interfaces each, vendor health OIDs), and run `go test -tags integration ./internal/poller -run Snmpsim` → each vendor detected with non-empty readings.
- [ ] **Step 5: Commit** `feat: poller, scheduler and vendor simulator data`.

### Task 8: Discovery

**Files:**
- Create: `internal/discovery/scan.go`
- Test: `internal/discovery/scan_test.go`

**Interfaces:**
- Produces: `discovery.ParseCIDR(s string) ([]netip.Addr, error)` (max 4096 addresses, skip network/broadcast for IPv4 prefixes ≤ /30); `discovery.Run(ctx, job store.DiscoveryJob, creds []snmpx.Auth, probe ProbeFunc, onFound func(Found)) (int, error)` with concurrency 128; `discovery.Found{IP netip.Addr; SysName, SysDescr, SysObjectID string; CredentialIndex int}`. New devices are created in the job's tenant, deduplicated by IP within the tenant.

- [ ] **Step 1: Failing tests** `TestDiscoveryRejectsLargeCIDR` (`10.0.0.0/8` and `abc` → error; `/20` ok with 4094 hosts); `TestDiscoveryFindsResponders` (fake probe answers .5 and .9 of a /28 → 2 Found, first matching credential index recorded); `TestDiscoveryDedup` (existing device IP not created twice).
- [ ] **Step 2: FAIL. Step 3: Implement. Step 4: PASS. Step 5: Commit** `feat: subnet discovery`.

### Task 9: Alert engine and notifiers

**Files:**
- Create: `internal/alerting/engine.go`, `internal/alerting/rules.go`, `internal/alerting/message.go`, `internal/notify/*.go`
- Test: `internal/alerting/engine_test.go`, `internal/notify/notify_test.go`

**Interfaces:**
- Consumes: `poller.Result`, `status.Event`, stores (rules, alerts, channels, events), `metrics.VM`.
- Produces: rule kinds exactly `device_down, port_down, cpu_high, mem_high, temp_high, if_util_high, if_errors, icmp_loss, icmp_rtt_high`; `alerting.Params{Threshold float64; ForSeconds int; Ports []int /*optional*/}`; `alerting.Engine.HandleResult(ctx, r poller.Result, evs []status.Event)`; firing requires the condition to hold for `ForSeconds` (tracked in memory per rule+subject, rebuilt on restart from open alerts); resolution when condition clears; flapping/unreachable devices never fire `device_down`.
- Rule scope: `store.Rule.Scope{DeviceIDs []int64; Tags []string}` (empty = all devices in tenant). `if_util_high` and `if_errors` compute rates from the previous `Result` of the same device kept in memory (first sample after start produces no rate).
- Produces: `alerting.DefaultRules(tenantID) []store.Rule` → device down (critical), uplink/any port down (warning, disabled by default), CPU > 90 % for 300 s (warning).
- Produces: `notify.Message{Title, Body string; Severity string; Resolved bool}`; `notify.Channel` interface `{ Send(ctx, m Message) error }`; constructors `notify.Telegram{BotToken, ChatID, BaseURL}`, `notify.WhatsAppCloud{Token, PhoneNumberID, To, BaseURL}`, `notify.WhatsAppGateway{URL, Method, Headers map[string]string, BodyTemplate string}` (placeholders `{{.Phone}} {{.Text}}`), `notify.Email{Host, Port, User, Pass, From, To}`, `notify.Webhook{URL, Secret}` (HMAC-SHA256 header `X-GNC-Signature`); `notify.Dispatch(ctx, chans []Channel, m Message) []error` sending in parallel with 10 s timeout each.
- Message copy (Indonesian): title `🔴 DOWN: <hostname> (<ip>)` / `✅ PULIH: <hostname> (<ip>)`, body includes tenant name and WIB time `15:04 WIB, 02 Jan 2006`.

- [ ] **Step 1: Failing tests** `TestDeviceDownFiresOnce` (became_down → one alert + one dispatch; repeated results → no new dispatch); `TestResolveNotifies`; `TestCPUForDuration` (cpu 95 at t0 → no alert; at t0+300s still 95 → alert); `TestFlappingDoesNotFire`; `TestTelegramPayload` (httptest receives `chat_id` and text); `TestWhatsAppGatewayTemplate`; `TestWebhookSignature`; `TestNotifierChannelFailureIsolated` (one channel hangs → others delivered, Dispatch returns within 11 s with one error).
- [ ] **Step 2: FAIL. Step 3: Implement. Step 4: PASS. Step 5: Commit** `feat: alert engine and notification channels`.

### Task 10: HTTP API, SSE and static UI

**Files:**
- Create: `internal/api/*.go`, `cmd/gncnms/main.go` (wire `server`, `migrate`)
- Test: `internal/api/api_test.go`

**Interfaces:**
- Consumes: everything above.
- Produces routes (JSON, prefix `/api/v1`):
  - `POST /auth/login {email,password}` → sets `gnc_session`; `POST /auth/logout`; `GET /me`.
  - `GET/POST /tenants`, `PATCH/DELETE /tenants/{id}` (platform_admin); creating a tenant inserts `DefaultRules`.
  - `GET/POST /users`, `PATCH/DELETE /users/{id}`.
  - `GET/POST /credentials`, `DELETE /credentials/{id}` (secrets never returned).
  - `GET /devices?status=&q=&tenant=`, `POST /devices`, `GET/PATCH/DELETE /devices/{id}`, `POST /devices/{id}/poll`, `GET /devices/{id}/ports`, `GET /devices/{id}/sensors`, `GET /devices/{id}/events`.
  - `GET /devices/{id}/graph?kind=&ifindex=&range=1h|6h|24h|7d|30d` → `[]metrics.Series`.
  - `GET /dashboard` → counts per status, open alerts by severity, top 10 interfaces by bps (from last poll), recent events.
  - `GET /alerts?state=open|all`, `POST /alerts/{id}/ack`.
  - `GET/POST /rules`, `PATCH/DELETE /rules/{id}`.
  - `GET/POST /channels`, `PATCH/DELETE /channels/{id}`, `POST /channels/{id}/test`.
  - `POST /discovery {tenant_id,cidr,credential_ids}`, `GET /discovery`.
  - `GET /stream` (SSE events `device`, `alert`, filtered by the principal's scope).
  - Everything else: serve embedded `web/dist` with SPA fallback to `index.html`.
- Every successful write (POST/PATCH/DELETE) appends `audit_log(user_id, tenant_id, action, target)`; `TestAuditOnWrite` covers it.
- Error body: `{"error":"<message>"}`; 401 unauthenticated, 403 role, 404 not found or other tenant, 400 validation.

- [ ] **Step 1: Failing tests** (httptest + `testutil.NewDB`): `TestLoginFlow`; `TestCrossTenant404` (viewer of A requests device/port/graph/alert/rule/channel of B → 404 for each); `TestViewerCannotWrite` (POST /devices → 403); `TestNOCScope` (noc assigned to A sees A only, can ack A alert); `TestCredentialsNeverReturnSecrets`; `TestGraphRequiresKnownKind` (400); `TestSSEFiltersByTenant`.
- [ ] **Step 2: FAIL. Step 3: Implement (chi router, JSON helpers, admin bootstrap from env on start). Step 4: PASS. Step 5: Commit** `feat: REST API, SSE and server wiring`.

### Task 11: Web UI

**Files:**
- Create: `web/` (Vite React TS): `src/main.tsx`, `src/api.ts`, `src/i18n/{id,en}.ts`, `src/i18n/index.tsx`, `src/theme.ts`, `src/styles.css`, `src/components/{Layout,StatusBadge,Chart,Table,Modal}.tsx`, `src/pages/{Login,Dashboard,Devices,DeviceDetail,AddDevice,Alerts,Rules,Channels,Credentials,Tenants,Users,Profile}.tsx`, `src/live.ts` (SSE)
- Test: `npm run typecheck`, `npm run build`, `scripts/ui-smoke.mjs` (Playwright)

**Interfaces:**
- Consumes: Task 10 routes.
- Produces: `web/dist` embedded by Task 10's static handler.
- Theme tokens in `src/theme.ts`: `productName = "GNC NMS"`, primary navy `#0B2545`, accent `#13A89E`, status colors up `#1A7F37`, warning `#BF8700`, down `#CF222E`, flapping `#8250DF`, unreachable `#6E7781`; logo placeholder text mark "GNC".
- Every visible string comes from `t("key")`; `id.ts` and `en.ts` must have identical key sets (typecheck via `satisfies Record<keyof typeof id, string>`).

- [ ] **Step 1: Scaffold** with Vite React TS; add `react-router-dom`, `uplot`. `npm run build` → `web/dist/index.html` exists.
- [ ] **Step 2: Build pages** per spec §12; Chart component wraps uPlot with range presets 1j/6j/24j/7h/30h (id) and drag-zoom; status updates applied from `/api/v1/stream`.
- [ ] **Step 3: `npm run typecheck && npm run build` — expect exit 0.**
- [ ] **Step 4: Smoke test** — with the dev stack running (Task 12 script), `node scripts/ui-smoke.mjs` logs in, visits Dashboard, Devices, DeviceDetail, Alerts and saves screenshots to `.dev/screens/`; expect no console errors and the device table shows the 5 simulated devices.
- [ ] **Step 5: Commit** `feat: Indonesian-first web UI`.

### Task 12: Packaging, dev stack and docs

**Files:**
- Create: `deploy/Dockerfile` (multi-stage: node build → go build → distroless), `deploy/docker-compose.yml` (`gncnms`, `postgres:16`, `victoriametrics/victoria-metrics` with `-retentionPeriod=13M`), `scripts/dev-stack.sh`, `README.md`, `Makefile` (`test`, `build`, `web`, `dev`)
- Test: end-to-end run

- [ ] **Step 1: `scripts/dev-stack.sh`** starts local PG (Task 2 script), downloads VictoriaMetrics release binary into `.dev/bin` if absent, starts snmpsim with `testdata/snmprec` on 127.0.0.1:1161, runs `gncnms migrate` and `gncnms server`, creates a demo tenant with 5 devices pointing at snmpsim.
- [ ] **Step 2: Run it; after 2 poll cycles** `curl` `/api/v1/devices` → 5 devices `status=up` with vendors cisco, mikrotik, ruijie, fortinet, aruba; `/api/v1/devices/{id}/graph?kind=traffic&range=1h` returns points.
- [ ] **Step 3: `docker compose -f deploy/docker-compose.yml config`** validates (run the stack if a Docker daemon is available).
- [ ] **Step 4: README.md** (Indonesian): what it is, quick start (Docker Compose and dev stack), env vars, roles, roadmap, open questions for GNC.
- [ ] **Step 5: `make test` (unit + integration) green. Commit** `chore: packaging, dev stack and README`.
