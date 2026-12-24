# Stage 1c: Active Clients Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** NOC staff and customers see who is connected to a MikroTik router, until when, and when each client was last seen over the past 30 days. Data comes from:
- DHCP leases over the RouterOS API;
- the hotspot, wireless and CAPsMAN SNMP pollers that already exist.

The stage also adds a "Pool DHCP penuh" alert.

**Architecture:**
- `internal/routeros` wraps go-routeros. It exposes three read commands and pins the router certificate on first use.
- `internal/routeros/routerostest` is a fake router. It speaks the sentence protocol over TLS and serves the tests and the dev stack.
- `internal/clients` holds:
  - a 5-minute DHCP and pool collector;
  - a feed that turns `feeds_clients` poller runs into client rows;
  - a daily purge.
- Storage:
  - client rows go in a new `clients` table;
  - `client_sources` records the last fetch for each (device, source).
- The API serves one device's clients and a scoped, audited search.
- The web gains:
  - RouterOS credentials;
  - a pin control in the device form;
  - a Klien tab and a Cari klien page;
  - a `dhcp_pool_usage` rule kind.

**Tech Stack:**
- Go (module `gncnms`, pgx/v5, chi/v5) with `github.com/go-routeros/routeros/v3` v3.0.1.
- PostgreSQL 16 and VictoriaMetrics.
- React 19 + TypeScript, tested with node --test.
- Playwright smoke test.

**Spec:**
- `docs/superpowers/specs/2026-12-22-fase1c-klien-aktif-design.md`: the stage 1c decisions.
- `docs/superpowers/specs/2026-12-20-fase1-poller-universal-design.md`, sections 10–15 and 17.

Where the two differ, the 1c design wins.

**Branch:** `feat/fase1c-klien-aktif`, cut from `feat/gnc-nms-mvp`.

## Decisions this plan makes

The 1c design (§6) leaves these to the builder.

- **Lease status.**
  - A DHCP lease that is not `bound` does not count as seen: it creates no row and refreshes none.
  - When a lease stops being bound, its row turns `connected=false` on the next fetch.
  - That row keeps its last `expires_at`, which the UI shows as "habis 09.14".
- **Last fetch per source.** `client_sources` keeps, for each device and source, the last run time, the last success and the last error. "Data terakhir" reads from it.
- **Truncated runs.** A poller run cut short by `max_rows` saves the rows it saw but disconnects nobody.
- **Audit scope.**
  - The device Klien tab reads `GET /devices/{id}/clients`: one device's rows, filtered in the browser. It is a device view, like the Tabel tab, and is not audited.
  - Searching across devices goes through `GET /clients`. Every call by `noc` or `platform_admin` is audited.
  - The Cari klien page searches only when the user presses Cari.
- **Pool alerts.**
  - Pool usage is evaluated from each collection directly. VictoriaMetrics is not queried.
  - A pool alert closes silently once its device is no longer eligible: credential removed, device disabled, or device deleted.
- **Pool chart.** The pool series is written but gets no chart in this stage.
- **Dev router.**
  - A dev-only binary, `cmd/fakerouteros`, runs the fake router in the dev stack.
  - Its certificate lives in `.dev/`, so the pin survives restarts.

## Global Constraints

**Dependencies and schema**
- One new Go dependency, `github.com/go-routeros/routeros/v3` v3.0.1. No new npm packages.
- One new migration, `internal/db/migrations/0007_clients.sql`. Earlier migrations are never edited.

**Client data**
- Sources are exactly `dhcp`, `hotspot`, `wireless`, `capsman`.
- A MAC is stored as a 48-bit address in lowercase, colon-separated (`3c:22:fb:1a:2b:3c`). Rows without a valid MAC are skipped.
- DHCP is fetched every 5 minutes, only for devices that have a RouterOS credential. A lease is connected only when `status = bound`.
- A failed fetch never changes client rows.

**RouterOS credentials and connection**
- `kind` is `routeros`.
- `tls_mode` is `tls_pinned` (the default) or `plain`. The port defaults to 8729 for `tls_pinned` and 8728 for `plain`.
- Plain is used only when chosen.
- The pin is the lowercase hex SHA-256 of the router certificate (64 characters).
- Exact texts:
  - error on a pin mismatch: `Sertifikat router berubah`;
  - plain-mode warning: `Hanya untuk jalur VPN`.
- Credentials are never returned to the browser (`json:"-"`). They are decrypted only in the collector, via `Reveal`, which is never reachable from HTTP.
- Router setup guide, shown exactly:

  ```routeros
  /certificate add name=gnc-api common-name=gnc-api days-valid=3650 key-size=2048
  /certificate sign gnc-api
  /ip service set api-ssl certificate=gnc-api address=<IP-server-GNC>/32 disabled=no
  /user group add name=gnc-ro policy=read,api
  /user add name=gnc-nms group=gnc-ro address=<IP-server-GNC>/32 password=<sandi-kuat>
  ```

**Metrics, retention and audit**
- Metric `gnc_dhcp_pool_used_percent`, with labels `tenant`, `device` and `pool`. `tenant` and `device` are decimal IDs, as in the other custom-poller series.
- Client retention:
  - `GNC_CLIENT_RETENTION`, default `720h`, minimum `1h`;
  - rows are deleted once `last_seen` is older than that;
  - the purge runs at start, then every 24 h.
- Audit actions:
  - `api_credential.create`, `api_credential.delete`;
  - `device.api_pin_reset`;
  - `clients.search`, only for `noc` and `platform_admin`.
- The hotspot remaining time stays hidden: hotspot rows have no `expires_at` (1c design §4.3).

**Permissions (Fase 1 spec §13)**

| Action | Who |
|---|---|
| View clients and search | Within the caller's scope (`viewScope`) |
| Manage RouterOS credentials, reset the pin | `auth.CanWrite`: `platform_admin`, and `tenant_admin` for its own tenant |
| `dhcp_pool_usage` rules | `auth.CanWrite`, as for every other rule |

**Language and copy**
- Code and comments are in English.
- UI copy is Indonesian-first, exactly as this plan writes it.
- `web/src/i18n/id.ts` is canonical. `en.ts` carries the same keys, which `npm run typecheck` enforces.

**Process**
- The custom-poll engine (`internal/custompoll`) does not change. Clients from SNMP come through the scheduler's existing `OnRun` hook.
- Commit by path: `git add -- <paths> && git commit -q -m "<msg>" -- <paths>`. Every message ends with:

  ```
  Co-Authored-By: <the attribution line your harness gives>
  Claude-Session: https://claude.ai/code/session_012xMYtvuSQGaAT8uMtnpxyd
  ```

- Go tests that touch the database need the dev database: run `bash scripts/dev-db.sh` once first.

## Review Focus

1. **Poller table cut short by `max_rows`.** A hotspot or wireless run that stopped early must not mark the unseen clients "putus". Pinned in Task 6 (`TestFeedTruncatedRunDisconnectsNobody`).
2. **Same MAC twice in one lease list** (two DHCP servers, or a stale static lease). The fetch must succeed and keep one row. Pinned in Task 5 (`TestClientsSyncDuplicateMAC`).
3. **Router that accepts TCP and never answers** (a stuck api service). Dial must give up within its timeout, and the collector must record a failure instead of hanging the pass. Pinned in Task 2 (`TestDialHonoursTimeout`) and Task 5 (`TestCollectFailureKeepsClients`).
4. **Search text with `%`, `_`, or a MAC written with dashes, dots, capitals or no separators.**
   - Wildcards match literally.
   - Every MAC spelling finds the same client.
   - Pinned in Task 7 (`TestClientSearchMatches`, `TestClientSearchWildcardsLiteral`) and Task 8 (`matchesClient`).
5. **`PATCH /devices/{id}` carrying `api_cert_sha256`.** It must not change the pin. The pin only comes from a real connection or a reset. Pinned in Task 1 (`TestDeviceAPIPin`) and Task 4 (`TestDevicePatchCannotSetPin`).

---

### Task 1: Schema and RouterOS credential store

**Files:**
- Create: `internal/db/migrations/0007_clients.sql`
- Create: `internal/store/apicredentials.go`
- Create: `internal/store/clients.go` (type only; methods come in Tasks 5 and 7)
- Modify: `internal/store/store.go`, `internal/store/devices.go`
- Test: `internal/store/apicredentials_test.go`

**Interfaces:**
- Produces:

  ```go
  // store
  const TLSPinned, TLSPlain = "tls_pinned", "plain"
  type APICredential struct {
      ID        int64     `json:"id"`
      TenantID  int64     `json:"tenant_id"`
      Name      string    `json:"name"`
      Kind      string    `json:"kind"`     // "routeros"
      Port      int       `json:"port"`
      TLSMode   string    `json:"tls_mode"` // TLSPinned | TLSPlain
      CreatedAt time.Time `json:"created_at"`
      User      string    `json:"-"`
      Password  string    `json:"-"`
  }
  func (r *APICredentials) Create(ctx context.Context, sc Scope, c APICredential) (APICredential, error)
  func (r *APICredentials) Get(ctx context.Context, sc Scope, id int64) (APICredential, error)
  func (r *APICredentials) List(ctx context.Context, sc Scope) ([]APICredential, error)
  func (r *APICredentials) Delete(ctx context.Context, sc Scope, id int64) error
  func (r *APICredentials) Reveal(ctx context.Context, id int64) (APICredential, error) // unscoped, collector only
  // Device gains:
  //   APICredentialID *int64 `json:"api_credential_id" db:"api_credential_id"`
  //   APICertSHA256   string `json:"api_cert_sha256" db:"api_cert_sha256"`
  func (r *Devices) SetAPIPin(ctx context.Context, id int64, sha string) error // unscoped; fills an empty pin only
  func (r *Devices) ResetAPIPin(ctx context.Context, sc Scope, id int64) error  // ErrNotFound outside sc
  // Store gains fields APICredentials *APICredentials and Clients *Clients.
  ```

- [ ] **Step 1: Write the failing tests** in `internal/store/apicredentials_test.go`. Build the store from `testutil.NewDB(t)` directly so the raw column can be read.

  ```go
  func TestAPICredentialStoreScopedAndSealed(t *testing.T)
  // create in tenant A: Name "Router kantor", User "gnc-nms", Password "rahasia-123"
  // List(only(B)) is empty; Get(only(B), id) is ErrNotFound
  // json.Marshal(created) contains neither "rahasia-123" nor "gnc-nms"
  // SELECT secret_enc FROM api_credentials does not contain "rahasia-123"
  // Reveal(id) returns User "gnc-nms", Password "rahasia-123"

  func TestAPICredentialDefaults(t *testing.T)
  // TLSMode "" -> stored TLSMode "tls_pinned", Port 8729
  // TLSMode "plain", Port 0 -> Port 8728
  // TLSMode "ssl" -> ErrInvalid; User "" -> ErrInvalid; Password "" -> ErrInvalid; Port 70000 -> ErrInvalid

  func TestDeviceAPICredentialSameTenant(t *testing.T)
  // device in A with APICredentialID of a B credential -> ErrInvalid on Create and on Update

  func TestDeviceAPIPin(t *testing.T)
  // SetAPIPin(id, 64×"a") stores it; SetAPIPin(id, 64×"b") leaves 64×"a"
  // Update with APICertSHA256 = 64×"c" keeps 64×"a"
  // ResetAPIPin(only(B), id) -> ErrNotFound; ResetAPIPin(only(A), id) -> pin ""
  // Delete of the credential leaves the device with APICredentialID == nil
  ```

- [ ] **Step 2: Run them to see them fail**
  - Run: `bash scripts/dev-db.sh && go test ./internal/store/ -run 'TestAPICredential|TestDeviceAPI' -count=1`
  - Expected: build failure, `undefined: store.APICredential`.

- [ ] **Step 3: Write the migration** `0007_clients.sql`:

  ```sql
  CREATE TABLE api_credentials (
      id         BIGSERIAL PRIMARY KEY,
      tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
      name       TEXT NOT NULL,
      kind       TEXT NOT NULL DEFAULT 'routeros' CHECK (kind IN ('routeros')),
      secret_enc TEXT NOT NULL,
      port       INT  NOT NULL DEFAULT 8729 CHECK (port BETWEEN 1 AND 65535),
      tls_mode   TEXT NOT NULL DEFAULT 'tls_pinned' CHECK (tls_mode IN ('tls_pinned','plain')),
      created_at TIMESTAMPTZ NOT NULL DEFAULT now()
  );
  ALTER TABLE devices
      ADD COLUMN api_credential_id BIGINT REFERENCES api_credentials(id) ON DELETE SET NULL,
      ADD COLUMN api_cert_sha256   TEXT NOT NULL DEFAULT '';
  CREATE TABLE clients (
      id         BIGSERIAL PRIMARY KEY,
      tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
      device_id  BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
      source     TEXT NOT NULL CHECK (source IN ('dhcp','hotspot','wireless','capsman')),
      mac        TEXT NOT NULL,
      ip         INET,
      name       TEXT NOT NULL DEFAULT '',
      detail     JSONB NOT NULL DEFAULT '{}',
      expires_at TIMESTAMPTZ,
      first_seen TIMESTAMPTZ NOT NULL,
      last_seen  TIMESTAMPTZ NOT NULL,
      connected  BOOLEAN NOT NULL DEFAULT true,
      UNIQUE (device_id, source, mac)
  );
  CREATE INDEX clients_tenant_mac  ON clients (tenant_id, mac);
  CREATE INDEX clients_tenant_ip   ON clients (tenant_id, ip);
  CREATE INDEX clients_tenant_name ON clients (tenant_id, lower(name));
  CREATE INDEX clients_last_seen   ON clients (last_seen);
  CREATE TABLE client_sources (
      device_id   BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
      source      TEXT NOT NULL,
      tenant_id   BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
      last_run_at TIMESTAMPTZ NOT NULL,
      last_ok_at  TIMESTAMPTZ,
      last_error  TEXT NOT NULL DEFAULT '',
      PRIMARY KEY (device_id, source)
  );
  ```

- [ ] **Step 4: Implement the store.**
  - `apicredentials.go` mirrors `credentials.go`:
    - scope predicate `($n::bool OR tenant_id = ANY($n+1))`;
    - the secret is the JSON `{"user":…,"password":…}`, sealed with the box;
    - defaults and validation as in `TestAPICredentialDefaults`.
  - In `devices.go`:
    - add the two columns to `Device` and `deviceCols`;
    - add `api_credential_id` to the explicit column lists of `Create` and `Update`;
    - `checkRefs` also checks that the API credential is in the device's tenant;
    - `Update` never writes `api_cert_sha256`;
    - `SetAPIPin` runs `UPDATE … SET api_cert_sha256=$2 WHERE id=$1 AND api_cert_sha256=''`.
  - `clients.go` holds only `type Clients struct{ pool *pgxpool.Pool }`.
  - Wire both repos in `New`.

- [ ] **Step 5: Run the tests to see them pass**
  - Run: `go test ./internal/store/ -run 'TestAPICredential|TestDeviceAPI' -count=1`. Expected: `ok`.
  - Then run: `go test ./internal/store/ ./internal/api/ -count=1`. Expected: `ok` for both.

- [ ] **Step 6: Commit**

  ```bash
  git add -- internal/db/migrations/0007_clients.sql internal/store/apicredentials.go internal/store/apicredentials_test.go internal/store/clients.go internal/store/store.go internal/store/devices.go
  git commit -q -m "feat: RouterOS credentials, device pin columns and client tables

  Co-Authored-By: <the attribution line your harness gives>
  Claude-Session: https://claude.ai/code/session_012xMYtvuSQGaAT8uMtnpxyd" -- internal/db/migrations/0007_clients.sql internal/store/apicredentials.go internal/store/apicredentials_test.go internal/store/clients.go internal/store/store.go internal/store/devices.go
  ```

### Task 2: RouterOS client and fake router

**Files:**
- Modify: `go.mod`, `go.sum`
- Create: `internal/routeros/client.go`, `internal/routeros/parse.go`
- Create: `internal/routeros/routerostest/server.go`
- Test: `internal/routeros/client_test.go`, `internal/routeros/parse_test.go`

**Interfaces:**
- Produces:

  ```go
  // routeros
  type Config struct {
      Addr           string        // host:port
      User, Password string
      Plain          bool          // false: TLS with pin (default); true only when chosen
      Pin            string        // lowercase hex SHA-256; "" trusts the first certificate
      Timeout        time.Duration // bounds dial+login and each command; 0 means 15s
  }
  var ErrCertChanged = errors.New("Sertifikat router berubah")
  func Dial(ctx context.Context, cfg Config) (*Conn, string, error) // fingerprint "" when Plain
  func (c *Conn) Leases(ctx context.Context) ([]Lease, error)
  func (c *Conn) Pools(ctx context.Context) ([]Pool, error)
  func (c *Conn) PoolsUsed(ctx context.Context) (map[string]int, error) // used addresses per pool name
  func (c *Conn) Close() error
  type Lease struct {
      IP, MAC, Name, Status, Server string // MAC as the router sent it
      ExpiresAfter time.Duration           // 0 when absent or "never"
  }
  type Pool struct{ Name string; Size int } // Size from ranges, 0 when unparseable
  func ParseDuration(s string) (time.Duration, bool)
  func PoolSize(ranges string) (int, error) // IPv4 only

  // routerostest
  type Options struct {
      Listen            string // default "127.0.0.1:0"
      User, Password    string
      Plain             bool
      Leases, Pools, Used []map[string]string
      CertFile, KeyFile string // when set: load, or create there if missing
  }
  func Start(opts Options) (*Server, error)
  func (s *Server) Addr() string
  func (s *Server) Fingerprint() string // "" when Plain
  func (s *Server) Commands() []string  // first word of every sentence received, in order
  func (s *Server) RotateCert() error
  func (s *Server) Close() error
  ```

- [ ] **Step 1: Add the dependency.**
  - Run `go get github.com/go-routeros/routeros/v3@v3.0.1`.
  - Then run `go doc github.com/go-routeros/routeros/v3` and `go doc github.com/go-routeros/routeros/v3/proto`.
  - Expected: the module resolves. Note the exact names of the context dial functions, `RunContext`, `Reply.Re[i].Map` and the proto reader and writer, before writing code.

- [ ] **Step 2: Write the failing tests.**
  - Fake routers come from `routerostest.Start`, with user `gnc-nms` and password `rahasia-123`.
  - In `parse_test.go`:

    ```go
    func TestParseDuration(t *testing.T)
    // "6h12m3s"->6h12m3s; "1d2h"->26h; "1w"->168h; "3m10s"->3m10s; "500ms"->500ms;
    // "1d03:04:05"->27h4m5s; "00:05:00"->5m; "never"->(0,false); ""->(0,false); "abc"->(0,false)

    func TestPoolSize(t *testing.T)
    // "10.0.0.1-10.0.0.27,10.0.0.32-10.0.0.47"->43; "10.10.1.10-10.10.1.254"->245;
    // "192.168.1.0/24"->256; "10.0.0.5"->1; "10.0.0.9-10.0.0.1"->error; "bad"->error; "fd00::1-fd00::9"->error
    ```

  - In `client_test.go`:

    ```go
    func TestDialPinsFirstCertificate(t *testing.T)
    // Dial(Pin "") -> fp == srv.Fingerprint(), len(fp)==64, fp lowercase hex; Dial(Pin fp) succeeds

    func TestDialRejectsChangedCertificate(t *testing.T)
    // srv.RotateCert(); Dial(Pin old fp) -> errors.Is(err, ErrCertChanged), err.Error() contains "Sertifikat router berubah";
    // srv.Commands() gained no "/login" from that attempt (the password was never sent)

    func TestPlainOnlyWhenChosen(t *testing.T)
    // plain fake: Dial(Plain false) fails, Dial(Plain true) succeeds with fp ""; TLS fake: Dial(Plain false) succeeds

    func TestOnlyThreeReadCommands(t *testing.T)
    // exported methods of *Conn (reflect) are exactly Close, Leases, Pools, PoolsUsed;
    // after calling the three, srv.Commands() == ["/login", "/ip/dhcp-server/lease/print", "/ip/pool/print", "/ip/pool/used/print"]

    func TestLeaseFieldFallbacks(t *testing.T)
    // {"active-address":"10.10.1.23","address":"10.10.1.200","active-mac-address":"3C:22:FB:1A:2B:3C",
    //  "mac-address":"00:00:00:00:00:01","host-name":"laptop-keuangan","status":"bound","expires-after":"6h12m","server":"dhcp1"}
    //   -> IP "10.10.1.23", MAC "3C:22:FB:1A:2B:3C", Name "laptop-keuangan", Status "bound", Server "dhcp1", ExpiresAfter 6h12m
    // {"address":"10.10.1.88","mac-address":"5C:CF:7F:00:00:01","comment":"hp-tamu","status":"waiting"}
    //   -> IP "10.10.1.88", MAC "5C:CF:7F:00:00:01", Name "hp-tamu", ExpiresAfter 0

    func TestPoolsAndUsed(t *testing.T)
    // pools [{name:pool-tamu, ranges:10.20.0.10-10.20.0.20}] -> [{pool-tamu 11}];
    // used: 10 rows pool=pool-tamu, 4 rows pool=pool-kantor -> map{pool-tamu:10, pool-kantor:4}

    func TestWrongPasswordIsNotCertError(t *testing.T) // err != nil and !errors.Is(err, ErrCertChanged)

    func TestDialHonoursTimeout(t *testing.T)
    // a raw TCP listener that accepts and never writes; Dial(Timeout 300ms) returns an error in under 2s
    ```

- [ ] **Step 3: Run them to see them fail**
  - Run: `go test ./internal/routeros/... -count=1`
  - Expected: build failure (undefined `Dial`, `routerostest.Start`).

- [ ] **Step 4: Implement `parse.go`.**
  - `ParseDuration` accepts both the `1w2d3h4m5s500ms` form and the `[Nw][Nd]HH:MM:SS` form.
  - `PoolSize` sums comma-separated items. An item is one of:
    - `a-b`: inclusive count, error if b < a;
    - `a`: 1 address;
    - `a/len`: 2^(32-len) addresses.

- [ ] **Step 5: Implement `client.go`.**
  - **TLS:**
    - `tls.Config{InsecureSkipVerify: true, VerifyConnection: …}`. RouterOS certificates are self-signed, so the pin is the trust.
    - `VerifyConnection` hashes `PeerCertificates[0].Raw` with SHA-256. On a mismatch with `Pin` it returns `ErrCertChanged`, during the handshake and before login. It records the observed fingerprint.
  - **Deadlines:** dial and login use the library's context variants, bounded by `Timeout`. Each command runs with its own `Timeout`.
  - **Commands:**
    - the three command words are unexported constants;
    - `Conn` has no generic run method;
    - lease fields fall back as in Fase 1 spec §10.1;
    - `PoolsUsed` counts `/ip/pool/used/print` rows by their `pool` value.

- [ ] **Step 6: Implement `routerostest/server.go`.**
  - Read and write sentences with the go-routeros `proto` package.
  - **Login:** `/login` with matching `=name=` and `=password=` gets `!done`. Anything else gets `!trap =message=invalid user name or password (6)`.
  - **Known commands:** one `!re` with `=key=value` words for each row, then `!done`.
  - **Unknown commands:** `!trap =message=no such command`, then `!done`.
  - **Recording:** record the first word of each sentence.
  - **Certificate:**
    - a self-signed ECDSA P-256 certificate (CN `gnc-test`);
    - generated at start, or loaded from or created at `CertFile`/`KeyFile`;
    - `RotateCert` swaps in a new one for later handshakes.

- [ ] **Step 7: Run the tests to see them pass**
  - Run: `go test ./internal/routeros/... -count=1 && go vet ./internal/routeros/...`
  - Expected: `ok` for both packages, and no vet output.

- [ ] **Step 8: Commit** `go.mod go.sum internal/routeros/` with message `feat: RouterOS API client with certificate pin, and a fake router` and the trailer.

### Task 3: RouterOS credential API and Kredensial page

**Files:**
- Modify: `internal/api/server.go` (routes), `internal/api/config.go` (handlers)
- Test: `internal/api/apicredentials_test.go`
- Create: `web/src/components/credentialData.ts`, `web/src/components/credentialData.test.mjs`
- Modify: `web/src/api.ts`, `web/src/pages/Credentials.tsx`, `web/src/i18n/id.ts`, `web/src/i18n/en.ts`

**Interfaces:**
- Consumes: `store.APICredentials` (Task 1).
- Produces:
  - **HTTP:**
    - `GET /api/v1/api-credentials`: list in `viewScope`, no secrets.
    - `POST /api/v1/api-credentials`: body `{tenant_id, name, user, password, port, tls_mode}`. Answers 201 with the credential.
    - `DELETE /api/v1/api-credentials/{id}`: answers 204.
  - **Web types:**
    - `export interface APICredential { id: number; tenant_id: number; name: string; kind: "routeros"; port: number; tls_mode: "tls_pinned" | "plain"; created_at: string }`.
    - `export const ROUTEROS_SETUP: string`: the five guide lines, joined by newlines.
    - `export function credentialKind(c: Credential | APICredential, t: T): string`.
    - `export function pinText(sha: string): string`.

- [ ] **Step 1: Write the failing Go tests** in `apicredentials_test.go`, using `newEnv` and `e.user`:

  ```go
  func TestAPICredentialsNeverReturnSecrets(t *testing.T)
  // platform_admin POST {tenant_id: A, name: "Router kantor", user: "gnc-nms", password: "rahasia-123"} -> 201;
  // the POST body and the GET /api-credentials body contain neither "rahasia-123" nor `"password"`;
  // the POST body contains `"tls_mode":"tls_pinned"` and `"port":8729`

  func TestAPICredentialPermissions(t *testing.T)
  // tenant_admin A: POST tenant A -> 201, POST tenant B -> 404, DELETE B's credential -> 404;
  // noc assigned A: POST -> 403, DELETE of A's -> 403; tenant_viewer A: POST -> 403

  func TestAPICredentialValidation(t *testing.T)
  // no password -> 400 with "password wajib diisi"; no user -> "username wajib diisi";
  // tls_mode "ssl" -> 400 "mode harus tls_pinned atau plain"; port 70000 -> 400 "port harus 1–65535"

  func TestAPICredentialAudited(t *testing.T)
  // create then delete -> audit_log has api_credential.create and api_credential.delete
  ```

- [ ] **Step 2: Run them to see them fail**
  - Run: `go test ./internal/api/ -run TestAPICredential -count=1`
  - Expected: FAIL with 404 or 405 on `/api-credentials`.

- [ ] **Step 3: Implement the handlers.**
  - List, create and delete mirror the SNMP ones in `config.go`: `tenantFor`, `auth.CanWrite` for writes, and audit.
  - Validation messages are exactly those in the test. A port of 0 is allowed and means the default.

- [ ] **Step 4: Run them to see them pass**
  - Run: `go test ./internal/api/ -count=1`
  - Expected: `ok`.

- [ ] **Step 5: Write the failing web test** `credentialData.test.mjs`:
  - `credentialKind` returns:
    - `"SNMP v2c"` for an SNMP credential with version `2c`;
    - `"RouterOS API (TLS, port 8729)"` for a `tls_pinned` credential;
    - `"RouterOS API (plain, port 8728)"` for a `plain` credential.
  - `ROUTEROS_SETUP.split("\n")` equals the five guide lines from Global Constraints.
  - `pinText(64-char hex)` gives the first 8 bytes in uppercase, colon-separated, then `…`, e.g. `3F:A2:9C:01:5D:77:E0:B4…`. `pinText("")` gives `""`.

- [ ] **Step 6: Run it to see it fail**
  - Run: `cd web && npm test`
  - Expected: FAIL, cannot find `credentialData.ts`.

- [ ] **Step 7: Implement `credentialData.ts` and the page.**
  - **i18n:** `nav.credentials` becomes "Kredensial" (en "Credentials").
  - **Table:**
    - columns Nama, Jenis (from `credentialKind`), Pelanggan (staff without a tenant filter, as today), Dibuat, and delete;
    - rows come from both `/credentials` and `/api-credentials`;
    - delete calls the endpoint for the row's kind.
  - **Add form:** the first field, "Jenis", offers "SNMP" and "RouterOS API". The SNMP fields stay as they are.
  - **RouterOS fields:**
    - Nama and Username;
    - Password (`type=password`, `autocomplete=new-password`);
    - Mode, with the options "TLS dengan pin sertifikat (port 8729)" and "Plain tanpa enkripsi (port 8728)";
    - Port, which follows the mode until the user edits it.
  - **Plain warning:** when Mode is plain, show under it "Hanya untuk jalur VPN: password dikirim tanpa enkripsi."
  - **Setup guide:**
    - a `<details>` headed "Panduan penyiapan router", holding `<pre>{ROUTEROS_SETUP}</pre>`;
    - under it: "Ganti <IP-server-GNC> dan <sandi-kuat>. GNC menyimpan sidik jari sertifikat router saat koneksi pertama berhasil."
  - **English:** give every new key an English text in `en.ts`.

- [ ] **Step 8: Run the web checks**
  - Run: `cd web && npm test && npm run typecheck && npm run build`
  - Expected: all tests pass, and typecheck and build exit 0.

- [ ] **Step 9: Commit** the Go and web files above with message `feat: RouterOS API credentials in the API and on the Kredensial page` and the trailer.

### Task 4: RouterOS credential in the device form

**Files:**
- Modify: `internal/api/server.go`: route `POST /devices/{id}/api-pin/reset`, and a `Server` field `CollectNow func(ctx context.Context, deviceID int64) error`.
- Modify: `internal/api/devices.go`
- Test: `internal/api/apicredentials_test.go` (append)
- Modify: `web/src/api.ts`, `web/src/components/DeviceForm.tsx`, `web/src/pages/DeviceDetail.tsx`, i18n

**Interfaces:**
- Consumes:
  - `Devices.ResetAPIPin` and the `Device` fields (Task 1);
  - `pinText` (Task 3).
- Produces:
  - `Server.CollectNow`, which Task 5 wires;
  - the web `Device` type gains `api_credential_id: number | null; api_cert_sha256: string`;
  - `DeviceInput` gains `api_credential_id`;
  - `DeviceForm` gains props `pin?: string; onPinReset?: () => void`.

- [ ] **Step 1: Write the failing tests** (append):

  ```go
  func TestDevicePatchCannotSetPin(t *testing.T)
  // device in A with a credential; st.Devices.SetAPIPin(id, 64×"a");
  // PATCH {"api_cert_sha256": 64×"b", "location": "Rak 2"} -> 200; stored pin 64×"a", location "Rak 2"

  func TestDeviceAPICredentialCrossTenant(t *testing.T)
  // PATCH device of A with api_credential_id of B's credential -> 400

  func TestResetAPIPinPermissions(t *testing.T)
  // tenant_admin A -> 200, pin ""; noc assigned A -> 403; tenant_viewer A -> 403; tenant_admin B -> 404;
  // audit_log has device.api_pin_reset

  func TestDeviceAPICredentialTriggersCollect(t *testing.T)
  // e.s.CollectNow sends ids on a channel; PATCH setting api_credential_id and POST reset each deliver the device id within 2s
  ```

- [ ] **Step 2: Run them to see them fail**
  - Run: `go test ./internal/api/ -run 'TestDevicePatchCannotSetPin|TestDeviceAPICredential|TestResetAPIPin' -count=1`
  - Expected: FAIL (route missing, field not copied).

- [ ] **Step 3: Implement.**
  - **`createDevice`** copies `APICredentialID`.
  - **Create and update:** after a successful create or update with `APICredentialID != nil`, call `go s.CollectNow(context.Background(), id)` when `CollectNow` is set.
  - **`resetAPIPin`:**
    - `s.device`, which answers 404 outside scope;
    - `auth.CanWrite`, else 403;
    - `ResetAPIPin`;
    - audit `device.api_pin_reset`;
    - `CollectNow`;
    - answer 200 with the reloaded device.

- [ ] **Step 4: Run them to see them pass**
  - Run: `go test ./internal/api/ -count=1`
  - Expected: `ok`.

- [ ] **Step 5: Implement the form.**
  - **New field "Kredensial RouterOS API",** after the SNMP port:
    - a select offering "Tanpa RouterOS API" plus the credentials of the selected tenant, from `GET /api-credentials?tenant=<id>`;
    - help text: "Untuk daftar klien DHCP dan pool. Hanya MikroTik.";
    - changing the tenant clears it, as for the SNMP credential.
  - **Pin status,** when `editing` and the device has an API credential:
    - pin `""`: "Sertifikat belum dipin. GNC menyimpannya saat koneksi pertama berhasil.";
    - otherwise: "Sertifikat dipin: {pinText}", plus a "Reset pin" button.
  - **Reset pin button:** it calls the reset endpoint, then:
    - shows the toast "Pin direset. GNC menyimpan sertifikat baru pada koneksi berikutnya.";
    - calls `onPinReset`.
  - **`DeviceDetail`** passes `pin={d.api_cert_sha256}` and reloads the device on reset.

- [ ] **Step 6: Run the web checks**
  - Run: `cd web && npm test && npm run typecheck && npm run build`
  - Expected: all exit 0.

- [ ] **Step 7: Commit** with message `feat: RouterOS credential and certificate pin in the device form` and the trailer.

### Task 5: DHCP and pool collector

**Files:**
- Modify: `internal/store/clients.go`
- Test: `internal/store/clients_test.go`
- Create: `internal/clients/mac.go`, `internal/clients/collector.go`
- Test: `internal/clients/mac_test.go`, `internal/clients/collector_test.go`
- Modify: `cmd/gncnms/main.go`

**Interfaces:**
- Consumes:
  - `routeros.Dial`, `Config`, `Lease`, `Pool` and `ErrCertChanged` (Task 2);
  - `APICredentials.Reveal` and `Devices.SetAPIPin` (Task 1);
  - `api.Server.CollectNow` (Task 4).
- Produces:

  ```go
  // store
  type ClientSeen struct {
      MAC, IP, Name string // MAC normalised; IP "" when unknown
      Detail        map[string]any
      ExpiresAt     *time.Time
  }
  type ClientSync struct {
      TenantID, DeviceID int64
      Source             string
      Seen               []ClientSeen
      At                 time.Time
      Complete           bool // false: the list was cut short, unseen rows keep their state
  }
  type ClientSource struct {
      Source    string     `json:"source"`
      LastRunAt time.Time  `json:"last_run_at"`
      LastOKAt  *time.Time `json:"last_ok_at"`
      LastError string     `json:"last_error"`
  }
  func (r *Clients) Sync(ctx context.Context, in ClientSync) error
  func (r *Clients) Failed(ctx context.Context, tenantID, deviceID int64, source, msg string, at time.Time) error
  func (r *Clients) Sources(ctx context.Context, deviceID int64) ([]ClientSource, error) // unscoped; callers check the device

  // clients
  const MetricPoolUsed = "gnc_dhcp_pool_used_percent"
  func NormalizeMAC(s string) (string, bool)
  type Router interface {
      Leases(ctx context.Context) ([]routeros.Lease, error)
      Pools(ctx context.Context) ([]routeros.Pool, error)
      PoolsUsed(ctx context.Context) (map[string]int, error)
      Close() error
  }
  type DialFunc func(ctx context.Context, cfg routeros.Config) (Router, string, error)
  func DialRouterOS(ctx context.Context, cfg routeros.Config) (Router, string, error)
  type PoolUsage struct { Name string; Used, Size int; Percent float64 }
  type PoolOutcome struct { Device store.Device; Pools []PoolUsage; At time.Time }
  type Collector struct {
      Store   *store.Store
      Writer  poller.Writer
      Dial    DialFunc
      Log     *slog.Logger
      Every   time.Duration // 0 means 5m
      Workers int           // 0 means 4
      Now     func() time.Time
      OnPools func(PoolOutcome)
      OnPass  func(eligible map[int64]bool) // after each pass: enabled devices with an API credential
  }
  func (c *Collector) Run(ctx context.Context) // a pass at start, then every Every
  func (c *Collector) Pass(ctx context.Context)
  func (c *Collector) CollectDevice(ctx context.Context, d store.Device) error
  func (c *Collector) CollectNow(ctx context.Context, deviceID int64) error // nil when not eligible
  ```

- [ ] **Step 1: Write the failing store tests** in `clients_test.go`. Read rows back with a small test helper that queries `clients` through the pool.

  ```go
  func TestClientsSyncUpsertsAndDisconnects(t *testing.T)
  // Sync dhcp at t0 with A(mac1, "10.0.0.1", "laptop") and B(mac2); Sync at t1 (Complete) with A(mac1, "10.0.0.9")
  // A: connected, ip 10.0.0.9, first_seen t0, last_seen t1; B: connected false, last_seen t0
  // Sources(dev): dhcp LastOKAt t1, LastError ""

  func TestClientsSyncIncompleteKeepsUnseen(t *testing.T)   // Complete false at t1 -> B still connected
  func TestClientsSyncDuplicateMAC(t *testing.T)            // Seen [mac1 "a", mac1 "b"] -> no error, one row, name "a"
  func TestClientsSyncPerSource(t *testing.T)               // a hotspot Sync does not disconnect the device's dhcp rows

  func TestClientsFailedChangesNothing(t *testing.T)
  // after a Sync at t1, Failed(dhcp, "Sertifikat router berubah", t2) -> rows unchanged;
  // source LastRunAt t2, LastOKAt t1, LastError "Sertifikat router berubah"
  ```

- [ ] **Step 2: Run them to see them fail**
  - Run: `go test ./internal/store/ -run TestClients -count=1`
  - Expected: build failure, `undefined: store.ClientSync`.

- [ ] **Step 3: Implement `Sync`, `Failed` and `Sources`.**
  - **`Sync`** runs in one transaction:
    1. Deduplicate `Seen` by MAC; the first one wins.
    2. Upsert each row on `(device_id, source, mac)`:
       - insert sets `first_seen = last_seen = At`, `connected = true`;
       - update sets ip, name, detail, `expires_at`, `last_seen = At`, `connected = true`.
    3. When `Complete`, set `connected = false` on the rows of that (device, source) that are connected and whose MAC is not in the seen list.
    4. Upsert `client_sources`: `last_run_at = last_ok_at = At`, `last_error = ''`.
  - **`Failed`** upserts only `client_sources`: `last_run_at` and `last_error`.

- [ ] **Step 4: Run them to see them pass**
  - Run: `go test ./internal/store/ -run TestClients -count=1`
  - Expected: `ok`.

- [ ] **Step 5: Write the failing collector tests.**
  - Setup:
    - a real DB;
    - a fake `Router` returned by a recording `DialFunc`;
    - a `Writer` that records samples;
    - a device in tenant A, status `up`, with a `tls_pinned` credential.
  - Tests:

    ```go
    func TestNormalizeMAC(t *testing.T)
    // "3C:22:FB:1A:2B:3C", "3c-22-fb-1a-2b-3c", "3c22.fb1a.2b3c", "3C22FB1A2B3C" -> "3c:22:fb:1a:2b:3c";
    // "", "00:11:22:33:44:55:66:77", "zz:22:fb:1a:2b:3c" -> ("", false)

    func TestCollectBoundLeasesOnly(t *testing.T)
    // leases: bound laptop-keuangan 3C:22:FB:1A:2B:3C expires 6h12m server dhcp1; waiting hp-tamu; bound with MAC "" ->
    // one dhcp row: mac "3c:22:fb:1a:2b:3c", name "laptop-keuangan", expires_at == at+6h12m, detail {"server":"dhcp1"}

    func TestCollectUsesCredential(t *testing.T)
    // dial cfg: Addr "<device ip>:8729", User/Password from the credential, Plain false;
    // with a plain credential (port 0 -> 8728): Addr ends ":8728", Plain true

    func TestCollectPinsFirstCertificate(t *testing.T)
    // dial returns fp 64×"a": device pin stored; first cfg.Pin "", second collect cfg.Pin 64×"a"

    func TestCollectFailureKeepsClients(t *testing.T)
    // a successful collect, then dial returns routeros.ErrCertChanged -> CollectDevice returns it;
    // rows still connected; Sources dhcp LastError "Sertifikat router berubah"

    func TestCollectPoolSamples(t *testing.T)
    // pools pool-tamu (11) used 10, pool-kantor (245) used 4, pool-kosong (0) ->
    // samples named gnc_dhcp_pool_used_percent for the first two only, labels {tenant, device, pool},
    // values ≈ 90.909 and ≈ 1.633; OnPools gets both with Used and Size

    func TestCollectorPassEligibility(t *testing.T)
    // devices: with credential (up), without credential, disabled with credential, down with credential ->
    // only the first is dialled; OnPass set = {first, down}
    ```

- [ ] **Step 6: Run them to see them fail**
  - Run: `go test ./internal/clients/ -count=1`
  - Expected: build failure (package missing).

- [ ] **Step 7: Implement `mac.go` and `collector.go`.**
  - **`NormalizeMAC`:**
    - strip `:`, `-` and `.`;
    - require exactly 12 hex digits;
    - format as lowercase colon pairs.
  - **`CollectDevice`:**
    1. `Reveal` the credential.
    2. Dial with `Pin: d.APICertSHA256`, `Timeout: 15s`.
    3. Fill an empty pin with `SetAPIPin`.
    4. Build `ClientSeen` from bound leases with a valid MAC. Set `ExpiresAt` when `ExpiresAfter > 0`. `Detail` is `{"server": …}`.
    5. Call `Sync` with `Complete: true`.
    6. Read pools and used, skipping pools of size 0. `Percent = used / size × 100`.
    7. Write the samples and call `OnPools`.
    8. Every error after the dial records `Failed` (source `dhcp`, `err.Error()`) and is returned.
  - **`Pass`:**
    - loads `Devices.AllActive`;
    - eligible devices are enabled and have `APICredentialID != nil`;
    - collects eligible devices that are not `down` or `unreachable`, on `Workers` goroutines;
    - logs failures at warn level;
    - then calls `OnPass`.
  - **Wiring in `main.go`:**
    - `collector := &clients.Collector{Store: st, Writer: vm, Dial: clients.DialRouterOS, Log: log}`;
    - `go collector.Run(ctx)`;
    - `srv.CollectNow = collector.CollectNow`.

- [ ] **Step 8: Run the tests to see them pass**
  - Run: `go test ./internal/clients/ ./internal/store/ -count=1 && go build ./...`
  - Expected: `ok` for both packages, and the build exits 0.

- [ ] **Step 9: Commit** with message `feat: DHCP lease and pool collector over the RouterOS API` and the trailer.

### Task 6: Clients from SNMP pollers

**Files:**
- Create: `internal/clients/feed.go`
- Test: `internal/clients/feed_test.go`
- Modify: `cmd/gncnms/main.go`: the custom scheduler's `OnRun` also calls `Feed`, and logs its error at warn level.

**Interfaces:**
- Consumes:
  - `store.Clients.Sync` and `Failed` (Task 5);
  - `NormalizeMAC` (Task 5);
  - `custompoll.Outcome` (existing).
- Produces: `func Feed(ctx context.Context, st *store.Store, o custompoll.Outcome) error`.

**Mapping.** Applies only when `o.Poller.Definition.FeedsClients` is set; that value is the source.
- MAC comes from field `mac`, and IP from field `ip`.
- Name comes from `user`, else `radio`, else `""`.
- `Detail` holds every other field the row has a value for, keyed by field name, except fields marked `hidden`.
- `ExpiresAt` is always nil (1c design §4.3).
- `Complete` is `!o.Result.Truncated`.
- A failed run records `Failed(source, o.Result.Err.Error())`.

- [ ] **Step 1: Write the failing tests.**
  - Pollers are built in memory with `Definition.FeedsClients` and the field list of the matching pack in `internal/pollerpack/packs/mikrotik.yaml`.
  - Rows go into `custompoll.Outcome.Result.Rows`.

  ```go
  func TestFeedHotspot(t *testing.T)
  // row {user:"budi", ip:"10.5.0.41", mac:"A4:83:E7:09:00:01", connected:3900, valid_until:600, bytes_in:1234}
  // -> hotspot row: name "budi", ip 10.5.0.41, mac "a4:83:e7:09:00:01", expires_at NULL,
  //    detail has "connected" and "bytes_in", and no "valid_until"

  func TestFeedWirelessNameFromRadio(t *testing.T)
  // row {mac:"64:D1:54:AA:00:02", iface:"7", radio:"AP-Lantai2", signal:-61} -> name "AP-Lantai2", ip NULL,
  //    detail.signal == -61, no "iface"

  func TestFeedSkipsRowsWithoutMAC(t *testing.T)    // rows with mac "" and "bukan-mac" skipped; the valid row stored
  func TestFeedIgnoresOtherPollers(t *testing.T)    // no feeds_clients -> no clients rows, no client_sources row
  func TestFeedFailedRun(t *testing.T)              // Result.Err "timeout" -> rows unchanged; hotspot LastError "timeout"

  func TestFeedTruncatedRunDisconnectsNobody(t *testing.T)
  // run 1 rows a, b; run 2 Truncated with only a -> b still connected
  ```

- [ ] **Step 2: Run them to see them fail**
  - Run: `go test ./internal/clients/ -run TestFeed -count=1`
  - Expected: build failure, `undefined: Feed`.

- [ ] **Step 3: Implement `Feed`** as mapped above, and wire it into `OnRun`.

- [ ] **Step 4: Run the tests to see them pass**
  - Run: `go test ./internal/clients/ -count=1 && go build ./...`
  - Expected: `ok`, and the build exits 0.

- [ ] **Step 5: Commit** with message `feat: clients from the hotspot, wireless and CAPsMAN pollers` and the trailer.

### Task 7: Client search API and 30-day retention

**Files:**
- Modify: `internal/store/clients.go`; Test: `internal/store/clients_test.go` (append)
- Create: `internal/clients/purge.go`; Test: `internal/clients/purge_test.go`
- Modify: `internal/config/config.go`; Test: `internal/config/config_test.go`
- Create: `internal/api/clients.go`; Modify: `internal/api/server.go`
- Test: `internal/api/clients_test.go`
- Modify: `cmd/gncnms/main.go`: `go clients.RunPurge(ctx, st, cfg.ClientRetention, 24*time.Hour, log)`

**Interfaces:**
- Consumes: `Sync` and `Sources` (Task 5).
- Produces:

  ```go
  // store
  type Client struct {
      ID         int64          `json:"id"`
      TenantID   int64          `json:"tenant_id"`
      DeviceID   int64          `json:"device_id"`
      Source     string         `json:"source"`
      MAC        string         `json:"mac"`
      IP         string         `json:"ip"` // "" when unknown
      Name       string         `json:"name"`
      Detail     map[string]any `json:"detail"`
      ExpiresAt  *time.Time     `json:"expires_at"`
      FirstSeen  time.Time      `json:"first_seen"`
      LastSeen   time.Time      `json:"last_seen"`
      Connected  bool           `json:"connected"`
      DeviceName string         `json:"device_name"` // hostname, else the device IP
      TenantName string         `json:"tenant_name"`
  }
  type ClientQuery struct {
      Q, Source string
      Connected *bool
      DeviceID  int64
      Limit     int // 0 means 500
  }
  func (r *Clients) Search(ctx context.Context, sc Scope, q ClientQuery) ([]Client, error)
  func (r *Clients) Purge(ctx context.Context, before time.Time) (int64, error)

  // clients
  func RunPurge(ctx context.Context, st *store.Store, retention, every time.Duration, log *slog.Logger)

  // config: ClientRetention time.Duration from GNC_CLIENT_RETENTION
  ```

  - **HTTP `GET /api/v1/clients?q=&source=&connected=&device_id=&tenant=`:**
    - answers `{"clients": Client[], "truncated": bool}`;
    - at most 500 rows (fetch 501 to decide `truncated`).
  - **HTTP `GET /api/v1/devices/{id}/clients`:**
    - answers `{"clients": Client[], "sources": ClientSource[], "truncated": bool}`;
    - at most 5000 rows;
    - not audited.

**Search rule.** The q-match tests do not settle the SQL, so it is spelled out here.
- **Text match:** when the trimmed `q` is empty, no text filter applies. Otherwise a row matches when any of these holds:
  - `lower(name) LIKE '%' || lower(q) || '%'`;
  - `host(ip) LIKE q || '%'`;
  - when q with `:`, `-` and `.` removed is non-empty and all hex: `replace(mac, ':', '') LIKE '%' || hex || '%'`.

  `%`, `_` and `\` in q are escaped (`ESCAPE '\'`).
- **Filters:** `source`, `connected` and `device_id` narrow the result. The scope predicate applies to the client's `tenant_id`.
- **Order:** `connected DESC, last_seen DESC, id`.

- [ ] **Step 1: Write the failing store and config tests**:

  ```go
  func TestClientSearchTenantIsolation(t *testing.T)
  // "laptop" rows in A and B; Search(only(A), Q "laptop") -> only A's; Scope{All: true} -> both

  func TestClientSearchMatches(t *testing.T)
  // row mac 3c:22:fb:1a:2b:3c, ip 10.10.1.23, name "Laptop-Keuangan":
  // Q "3C22FB", "3c-22-fb", "1a:2b", "10.10.1.", "keuangan" find it; "10.10.2." and "zz" do not

  func TestClientSearchWildcardsLiteral(t *testing.T) // names "a_b" and "axb": Q "a_b" -> only "a_b"; Q "%" -> none

  func TestClientSearchFilters(t *testing.T)
  // Source "hotspot", Connected &false, DeviceID each narrow; connected rows come first, then last_seen desc;
  // Limit 1 -> 1 row

  func TestClientsPurge(t *testing.T) // last_seen now-31d and now-29d; Purge(now-720h) -> 1 deleted, the 29-day row stays

  func TestClientRetentionConfig(t *testing.T)
  // unset -> 720h; "48h" -> 48h; "30m" and "abc" -> error containing "GNC_CLIENT_RETENTION"
  ```

- [ ] **Step 2: Run them to see them fail**
  - Run: `go test ./internal/store/ ./internal/config/ -run 'TestClientSearch|TestClientsPurge|TestClientRetention' -count=1`
  - Expected: build failure (`undefined: store.ClientQuery`, `ClientRetention`).

- [ ] **Step 3: Implement `Search`, `Purge`, the config field and `RunPurge`.**
  - `RunPurge` purges once at start, then every `every`.
  - It purges rows older than `now - retention` and logs the count when it is greater than 0.

- [ ] **Step 4: Write the failing purge and API tests**:

  ```go
  func TestRunPurgeRemovesOldRowsAtStart(t *testing.T) // RunPurge(retention 720h, every 1h) removes a 31-day row within 2s, then ctx is cancelled

  func TestClientSearchAPIScopes(t *testing.T)
  // tenant_viewer A sees only A's rows; noc assigned A sees A's, not B's; platform_admin sees both; admin ?tenant=B -> only B's

  func TestClientSearchAuditedForStaff(t *testing.T)
  // noc GET /clients?q=laptop -> audit row clients.search whose target contains `q="laptop"`;
  // tenant_admin GET /clients?q=laptop adds no audit row

  func TestClientSearchValidation(t *testing.T) // source=foo -> 400; connected=maybe -> 400; q of 101 characters -> 400
  func TestClientSearchTruncated(t *testing.T)  // 501 rows (one Sync) -> 500 returned, truncated true

  func TestDeviceClients(t *testing.T)
  // tenant_viewer A GET /devices/{A dev}/clients -> clients and sources; B's device -> 404; noc call adds no audit row
  ```

- [ ] **Step 5: Run them to see them fail**
  - Run: `go test ./internal/clients/ ./internal/api/ -run 'TestRunPurge|TestClientSearch|TestDeviceClients' -count=1`
  - Expected: FAIL (`undefined: RunPurge`; 404 on `/clients`).

- [ ] **Step 6: Implement the handlers.**
  - **Validation:**
    - `source` must be empty or one of the four sources;
    - `connected` must be empty, `true` or `false`;
    - `q` at most 100 characters: "teks pencarian terlalu panjang".
  - **Audit (staff only):**
    - target `q="<q>" source=<s> connected=<c> device=<id> tenant=<tid>`, leaving out empty parts;
    - audit tenant ID: the `tenant` query parameter, else 0.
  - **Device route:** `s.device` for scope, `Search` with `DeviceID` and `Limit` 5000, then `Sources`.

- [ ] **Step 7: Run the tests to see them pass**
  - Run: `go test ./internal/... -count=1 2>&1 | tail -25`
  - Expected: every package `ok`, no `FAIL`.

- [ ] **Step 8: Commit** with message `feat: client search API with audit, and 30-day client retention` and the trailer.

### Task 8: Klien tab

**Files:**
- Modify: `web/src/api.ts`
- Create: `web/src/components/clientData.ts`, `web/src/components/clientData.test.mjs`, `web/src/components/ClientsTab.tsx`
- Modify: `web/src/pages/DeviceDetail.tsx`, `web/src/i18n/id.ts`, `web/src/i18n/en.ts`

**Interfaces:**
- Consumes: `GET /devices/{id}/clients` (Task 7).
- Produces:

  ```ts
  export type ClientSource = "dhcp" | "hotspot" | "wireless" | "capsman";
  export interface Client {
    id: number; tenant_id: number; device_id: number; source: ClientSource; mac: string; ip: string; name: string;
    detail: Record<string, unknown>; expires_at: string | null; first_seen: string; last_seen: string; connected: boolean;
    device_name: string; tenant_name: string;
  }
  export interface ClientSourceState { source: ClientSource; last_run_at: string; last_ok_at: string | null; last_error: string }
  export interface DeviceClients { clients: Client[]; sources: ClientSourceState[]; truncated: boolean }
  // clientData.ts
  export const SOURCES: ClientSource[]; // ["dhcp", "hotspot", "wireless", "capsman"]
  export function matchesClient(c: Client, q: string): boolean; // same rule as the server search
  export function filterClients(list: Client[], f: { q: string; source: ClientSource | ""; showGone: boolean }): Client[];
  export function sourceCounts(list: Client[], showGone: boolean): Record<"all" | ClientSource, number>;
  export function durationText(seconds: number, t: T): string;
  export function expiryText(c: Client, now: Date, t: T, locale: string): string;
  export function seenText(iso: string, now: Date, t: T, locale: string): string;
  export function staleNote(s: ClientSourceState, t: T, locale: string): string | null;
  ```

**Copy** (id; en gets a translation of each):

| Key | Text |
|---|---|
| `det.tab.clients` | "Klien" |
| `cl.search` | "Cari MAC, IP, atau nama" |
| `cl.all` | "Semua" |
| `cl.src.dhcp` | "DHCP" |
| `cl.src.hotspot` | "Hotspot" |
| `cl.src.wireless` | "Wireless" |
| `cl.src.capsman` | "CAPsMAN" |
| `cl.showGone` | "tampilkan yang sudah putus" |
| `cl.col.status` | "Status" |
| `cl.col.name` | "Nama / user" |
| `cl.col.ip` | "IP" |
| `cl.col.mac` | "MAC" |
| `cl.col.source` | "Sumber" |
| `cl.col.expires` | "Waktu habis" |
| `cl.col.seen` | "Terakhir terlihat" |
| `cl.on` | "terhubung" |
| `cl.off` | "putus" |
| `cl.lease` | "lease {d}" |
| `cl.ended` | "habis {at}" |
| `cl.now` | "baru saja" |
| `cl.today` | "hari ini {at}" |
| `cl.yesterday` | "kemarin {at}" |
| `cl.dur.dh` | "{d} h {h} j" |
| `cl.dur.hm` | "{h} j {m} m" (minutes padded to two digits) |
| `cl.dur.m` | "{m} m" |
| `cl.dur.lt` | "< 1 m" |
| `cl.stale` | "{source}: data terakhir {at}. Pengambilan terakhir gagal: {error}" |
| `cl.never` | "{source}: belum pernah berhasil diambil. {error}" |
| `cl.empty` | "Belum ada klien yang cocok." |
| `cl.truncated` | "Menampilkan {n} klien pertama." |

- [ ] **Step 1: Write the failing test** `clientData.test.mjs`.
  - Use `now = new Date(2026, 11, 22, 12, 0)` (local time), locale `"id"`, and the `t` helper of `pollerData.test.mjs`.
  - Cases:
    - `matchesClient` with mac `3c:22:fb:1a:2b:3c`, ip `10.10.1.23`, name `laptop-keuangan`:
      - true for `"3C22FB"`, `"3c-22"`, `"10.10.1."`, `"keuangan"` and `""`;
      - false for `"10.10.2."`.
    - `filterClients`:
      - `showGone: false` drops `connected: false`;
      - `source: "hotspot"` keeps only hotspot rows;
      - `q` narrows.
    - `sourceCounts`: fixture of 2 connected DHCP, 1 connected hotspot and 1 disconnected DHCP.
      - With `showGone: false`: `{all: 3, dhcp: 2, hotspot: 1, wireless: 0, capsman: 0}`.
      - With `showGone: true`: `all: 4`.
    - `durationText`:

      | Seconds | Text |
      |---|---|
      | 22320 | `"6 j 12 m"` |
      | 3900 | `"1 j 05 m"` |
      | 720 | `"12 m"` |
      | 30 | `"< 1 m"` |
      | 183600 | `"2 h 3 j"` |

    - `expiryText`:

      | Row | Text |
      |---|---|
      | connected dhcp expiring at now + 6 h 12 m | `"lease 6 j 12 m"` |
      | disconnected, expired today at 09.14 | `"habis 09.14"` |
      | disconnected, expired 21 Dec 09.14 | `"habis 21 Des 09.14"` |
      | hotspot with `expires_at` null | `"—"` |

    - `seenText`:

      | Last seen | Text |
      |---|---|
      | 3 minutes ago | `"baru saja"` (anything under 10 minutes) |
      | today 09.10 | `"hari ini 09.10"` |
      | yesterday 23.05 | `"kemarin 23.05"` |
      | 20 Dec 08.00 | `"20 Des 08.00"` |

    - `staleNote`:
      - no error → `null`;
      - error with `last_ok_at` today at 12.05 → `"DHCP: data terakhir 12.05. Pengambilan terakhir gagal: Sertifikat router berubah"`;
      - `last_ok_at` null → `"DHCP: belum pernah berhasil diambil. Sertifikat router berubah"`.

- [ ] **Step 2: Run it to see it fail**
  - Run: `cd web && npm test`
  - Expected: FAIL, cannot find `clientData.ts`.

- [ ] **Step 3: Implement `clientData.ts`.**
  - Times use `Intl.DateTimeFormat` with the given locale: `"09.14"` and `"21 Des"` for `id`.
  - A day is one or more full 24 h.

- [ ] **Step 4: Run it to see it pass**
  - Run: `cd web && npm test`
  - Expected: all pass.

- [ ] **Step 5: Build `ClientsTab.tsx` and wire it into `DeviceDetail`.** Layout per Fase 1 spec §12:
  - **Filter row:**
    - the search input, which filters as the user types (no server call);
    - a `.seg` group of chips: Semua, plus each source with a count above 0, each labelled with its count;
    - the "tampilkan yang sudah putus" checkbox.
  - **Stale notes:** one `staleNote` line per failing source, above the table.
  - **Table:**
    - columns Status (`Led` up or unknown, with "terhubung"/"putus"), Nama / user, IP, MAC (mono), Sumber, Waktu habis, Terakhir terlihat;
    - `cl.empty` when nothing matches;
    - `cl.truncated` when `truncated`.
  - **In `DeviceDetail`:**
    - `Tab` gains `"clients"`;
    - load `/devices/${id}/clients` and reload it on the live device event;
    - show the tab between Sensor and Event, only when there are clients or sources;
    - the tab's count is the number of connected clients.

- [ ] **Step 6: Run the web checks**
  - Run: `cd web && npm test && npm run typecheck && npm run build`
  - Expected: all exit 0.

- [ ] **Step 7: Commit** with message `feat: Klien tab on the device page` and the trailer.

### Task 9: Cari klien page

**Files:**
- Create: `web/src/pages/Clients.tsx`
- Modify: `web/src/main.tsx` (route `clients`), `web/src/components/Layout.tsx` (nav item), `web/src/api.ts`, `web/src/components/clientData.ts`, `web/src/components/clientData.test.mjs`, i18n

**Interfaces:**
- Consumes:
  - `GET /clients` (Task 7);
  - `expiryText`, `seenText` and `SOURCES` (Task 8).
- Produces:
  - `export interface ClientSearch { clients: Client[]; truncated: boolean }`;
  - `export function searchPath(f: { q: string; source: ClientSource | ""; showGone: boolean; tenant?: number }): string`.

**Copy:**

| Key | Text |
|---|---|
| `nav.clients` | "Cari klien" |
| `cs.sub` | "Cari perangkat pelanggan yang terhubung lewat MAC, IP, atau nama. Riwayat disimpan 30 hari." |
| `cs.audit` | "Setiap pencarian oleh tim GNC dicatat di log audit." (staff only) |
| `cs.allSources` | "Semua sumber" |
| `cs.go` | "Cari" |
| `cs.start` | "Ketik MAC, IP, atau nama, lalu tekan Cari." |
| `cs.none` | "Tidak ada klien yang cocok." |
| `cs.truncated` | "Menampilkan 500 hasil pertama. Persempit pencarian." |
| `cs.col.device` | "Perangkat" |
| `cs.col.tenant` | "Pelanggan" |

- [ ] **Step 1: Write the failing test** (append to `clientData.test.mjs`):
  - `searchPath({q: " laptop ", source: "", showGone: false})` → `"/clients?q=laptop&connected=true"`.
  - `searchPath({q: "3c:22", source: "dhcp", showGone: true, tenant: 4})` → `"/clients?q=3c%3A22&source=dhcp&tenant=4"`.

- [ ] **Step 2: Run it to see it fail**
  - Run: `cd web && npm test`
  - Expected: FAIL, `searchPath` is not exported.

- [ ] **Step 3: Implement `searchPath` and the page.**
  - `PageHead` "Cari klien" with `cs.sub`, plus `cs.audit` for staff.
  - **Form:**
    - the input (placeholder `cl.search`);
    - a source select (`cs.allSources` plus the four sources);
    - the "tampilkan yang sudah putus" checkbox;
    - a "Cari" submit button.
  - **Search timing:** a search runs only on submit, with the session's tenant filter.
  - **Results:**
    - the tab's columns, plus Perangkat (a link to `/devices/{device_id}?tab=clients`);
    - plus Pelanggan when the user is staff and no tenant filter is set.
  - **Empty states:**
    - before the first search: `cs.start`;
    - no rows: `cs.none`;
    - truncated: `cs.truncated`.
  - **Navigation:**
    - route `clients` for every role;
    - nav item under Pemantauan, after Alert.

- [ ] **Step 4: Run the web checks**
  - Run: `cd web && npm test && npm run typecheck && npm run build`
  - Expected: all exit 0.

- [ ] **Step 5: Commit** with message `feat: Cari klien page` and the trailer.

### Task 10: Pool DHCP penuh alert

**Files:**
- Modify: `internal/alerting/rules.go`, `internal/alerting/message.go`
- Create: `internal/alerting/pools.go`
- Test: `internal/alerting/pools_test.go`, `internal/api/poolrules_test.go`
- Modify: `cmd/gncnms/main.go`: wire the collector's `OnPools` and `OnPass` to the engine.
- Modify: `web/src/pages/Rules.tsx`, `web/src/components/pollerData.ts`, `web/src/components/pollerData.test.mjs`, i18n

**Interfaces:**
- Consumes: `clients.PoolOutcome`, `PoolUsage` and `Collector.OnPools`/`OnPass` (Task 5).
- Produces:

  ```go
  const KindDHCPPool = "dhcp_pool_usage" // added to Kinds
  func (e *Engine) HandlePools(ctx context.Context, o clients.PoolOutcome)
  func (e *Engine) ReconcilePools(ctx context.Context, eligible map[int64]bool, at time.Time)
  ```

  - Web: `export function thresholdDefault(kind: string, current: number): number` in `pollerData.ts`.

**Behaviour.** For each enabled `dhcp_pool_usage` rule whose scope covers the device:
- **One check per pool:**
  - subject `dhcp_pool_usage:<device id>:<pool name>`;
  - label `pool <name>`;
  - firing when `Percent >= Threshold`.
- **Detail:** `terpakai {used} dari {size} alamat ({pct}%), batas {threshold}%` followed by `forText`. `pct` has one decimal.
- **Engine path:** use `e.apply`, so `for_seconds` applies.
- **Vanished pools:** open alerts for pools missing from the outcome close silently, as in `HandleCustom`.
- **`ReconcilePools`:** silently closes every open pool alert whose device is not in `eligible`.
- **`Validate`:** the threshold must be greater than 0 and at most 100, else "threshold harus 1–100 untuk pool DHCP".
- **Title:** `kindLabel` in `message.go` gains `KindDHCPPool: "Pool DHCP penuh"`, so a firing title reads `⚠️ Pool DHCP penuh: mikrotik-edge-01 (127.0.0.12) — pool pool-tamu`.

- [ ] **Step 1: Write the failing Go tests.** Follow the fake sender and rule setup of `internal/alerting/custom_test.go`.

  ```go
  func TestValidateDHCPPool(t *testing.T) // threshold 0 and 101 -> error; 90 -> nil

  func TestPoolAlertFiresAndResolves(t *testing.T)
  // threshold 90, for 0: pools pool-tamu 10/11 (90.9), pool-kantor 4/245 -> one alert, subject
  // "dhcp_pool_usage:<dev>:pool-tamu", title contains "Pool DHCP penuh",
  // details contain "terpakai 10 dari 11 alamat (90.9%), batas 90%";
  // then pool-tamu 5/11 -> resolved; sender saw fired then resolved

  func TestPoolAlertWaitsForSeconds(t *testing.T) // for 600: outcomes at t, t+5m -> none; t+10m -> fired
  func TestPoolAlertVanishedPoolClosesSilently(t *testing.T) // open pool-tamu alert; next outcome without pool-tamu -> closed, no resolve message
  func TestReconcilePoolsClosesIneligible(t *testing.T)     // open alert on device D; ReconcilePools({}) closes it silently; ReconcilePools({D:true}) does not

  func TestPoolRuleAPI(t *testing.T)
  // tenant_admin A POST /rules {kind:"dhcp_pool_usage", params:{threshold:90}} -> 201;
  // noc assigned A -> 403; threshold 150 -> 400
  ```

- [ ] **Step 2: Run them to see them fail**
  - Run: `go test ./internal/alerting/ ./internal/api/ -run 'DHCPPool|PoolAlert|ReconcilePools|PoolRule' -count=1`
  - Expected: build failure, `undefined: KindDHCPPool`.

- [ ] **Step 3: Implement `pools.go`, the `Validate` and `kindLabel` changes, and the wiring.**
  - Format `pct` with `fmtNum(math.Round(p*10)/10)`, which writes a decimal point (`90.9`).

- [ ] **Step 4: Run them to see them pass**
  - Run: `go test ./internal/... -count=1 2>&1 | tail -25`
  - Expected: every package `ok`.

- [ ] **Step 5: Write the failing web test** (append to `pollerData.test.mjs`):
  - `thresholdDefault("dhcp_pool_usage", 80)` → `90`;
  - `thresholdDefault("cpu_high", 80)` → `80`.

- [ ] **Step 6: Run it to see it fail**
  - Run: `cd web && npm test`
  - Expected: FAIL, `thresholdDefault` is not exported.

- [ ] **Step 7: Implement the Rules page change.**
  - `KINDS` gains `"dhcp_pool_usage"`.
  - Choosing it sets the threshold through `thresholdDefault`.
  - For this kind, the threshold label is "Batas terpakai (%)" (`ru.thresholdPct`), with `min=1 max=100`.
  - The rules list shows `90%` for this kind.
  - New i18n: `kind.dhcp_pool_usage` "Pool DHCP penuh".

- [ ] **Step 8: Run the web checks**
  - Run: `cd web && npm test && npm run typecheck && npm run build`
  - Expected: all exit 0.

- [ ] **Step 9: Commit** with message `feat: Pool DHCP penuh alert` and the trailer.

### Task 11: Demo router, smoke test and docs

**Files:**
- Create: `cmd/fakerouteros/main.go`, `internal/routeros/routerostest/demo.go`
- Test: `internal/routeros/routerostest/demo_test.go`
- Modify: `scripts/dev-stack.sh`, `scripts/dev-seed.py`, `scripts/ui-smoke.mjs`
- Modify: `README.md`, `DESIGN.md`, `docs/roadmap/2026-12-20-paritas-solarwinds.md`

**Interfaces:**
- Consumes: everything above.
- Produces:
  - `func Demo() (leases, pools, used []map[string]string)` in `routerostest`;
  - the binary `fakerouteros` with flags `-listen` (default `127.0.0.12:8729`), `-cert`, `-key`, `-user` (default `gnc-nms`) and `-password` (default `gnc-demo-api`).

**Demo data:**

| host-name / comment | address | MAC | status | expires-after | server |
|---|---|---|---|---|---|
| `laptop-keuangan` | active 10.10.1.23 | active 3C:22:FB:1A:2B:3C | bound | 6h12m | dhcp-kantor |
| `printer-lt2` | active 10.10.1.40 | active 00:1B:A9:4C:22:10 | bound | 23h50m | dhcp-kantor |
| `hp-direktur` | active 10.10.1.51 | active 9C:E0:63:7A:11:02 | bound | 2h05m | dhcp-kantor |
| comment `cctv-gerbang`, no host-name | active 10.10.1.60 | active E0:50:8B:33:44:55 | bound | 1d2h | dhcp-kantor |
| `hp-tamu` | 10.20.0.15 | 5C:CF:7F:01:02:03 | waiting | — | dhcp-tamu |

Pools:
- `pool-kantor`, ranges `10.10.1.10-10.10.1.254`, with 4 used rows;
- `pool-tamu`, ranges `10.20.0.10-10.20.0.20`, with 10 used rows (10.20.0.10–19), which is 90.9%.

- [ ] **Step 1: Write the failing test** `demo_test.go`. Start a fake router with `Demo()` data, dial it with `routeros.Dial`, and assert:
  - 5 leases, 4 of them bound;
  - pools `pool-kantor` (245) and `pool-tamu` (11);
  - used `{pool-kantor: 4, pool-tamu: 10}`.

- [ ] **Step 2: Run it to see it fail**
  - Run: `go test ./internal/routeros/... -run TestDemo -count=1`
  - Expected: build failure, `undefined: Demo`.

- [ ] **Step 3: Implement `demo.go` and `cmd/fakerouteros/main.go`.**
  - The binary serves `Demo()` with TLS.
  - It loads or creates the certificate at `-cert`/`-key`.
  - It stops on SIGINT or SIGTERM.

- [ ] **Step 4: Run it to see it pass**
  - Run: `go test ./internal/routeros/... -count=1 && go build ./...`
  - Expected: `ok`, and the build exits 0.

- [ ] **Step 5: Extend the dev stack.**
  - **`dev-stack.sh`:**
    - build `.dev/bin/fakerouteros`, under the same rebuild rule as `gncnms`;
    - run it as service `fakeros` after snmpsim, with `-cert "$DEV/fakeros.crt" -key "$DEV/fakeros.key"` and log `.dev/logs/fakeros.log`;
    - `stop` and `status` include it;
    - the closing message adds "Router tiruan (RouterOS API): 127.0.0.12:8729".
  - **`dev-seed.py`** works in the demo tenant, in this order, each step only when missing:
    1. a rule "Pool DHCP penuh": kind `dhcp_pool_usage`, threshold 90, for_seconds 0, severity `warning`, enabled;
    2. credential "Router tiruan": user `gnc-nms`, password `gnc-demo-api`, `tls_pinned`, port 8729;
    3. `PATCH` the MikroTik simulator device (IP `ips[VENDORS.index("mikrotik")]`) with that `api_credential_id`.

    The order puts the rule in place before the first collection. Print `  RouterOS API: mikrotik-edge-01 -> Router tiruan`.

- [ ] **Step 6: Extend `scripts/ui-smoke.mjs`.** Use exact locators. Wait for collected data by reloading for up to 30 s, the way `waitForTables` does.
  1. Kredensial lists "Router tiruan" with a Jenis cell starting "RouterOS API".
  2. `mikrotik-edge-01`:
     - `?tab=clients` shows a row with "laptop-keuangan";
     - the chips "DHCP" and "Hotspot" are present;
     - screenshot `clients-tab.png`.
  3. The `mikrotik-edge-01` edit form shows "Sertifikat dipin".
  4. Cari klien:
     - type `3c22fb` and press Cari;
     - a row shows "laptop-keuangan" and the link "mikrotik-edge-01";
     - screenshot `client-search.png`.
  5. Alert shows an open alert whose title contains "Pool DHCP penuh".

- [ ] **Step 7: Run the end-to-end checks.**
  1. Run `GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start`, then `make smoke`. Expected: the last line is `ui smoke ok`.
  2. Run `bash scripts/dev-stack.sh stop`.
  3. Run `make test`. Expected: exit 0, no `FAIL`, no `postgres unavailable`, web tests all pass.

- [ ] **Step 8: Update the docs.**
  - **README.md:**
    - **Env var row:** `GNC_CLIENT_RETENTION` | | `720h` | "Lama riwayat klien disimpan sejak terakhir terlihat; dihapus tiap hari (minimal 1h)".
    - **New section "RouterOS API (klien DHCP)":**
      - the five setup commands;
      - how the certificate pin and reset work;
      - the plain-mode warning "Hanya untuk jalur VPN";
      - the 1c design §5 checklist, plus one item: "api-ssl menawarkan TLS 1.2".
  - **DESIGN.md:** components for the Klien tab, the Cari klien page and the credential kind picker, and a changelog line.
  - **Roadmap:** mark stage 1c as built.

- [ ] **Step 9: Commit** the files above with message `test: demo RouterOS router, smoke covers clients; docs` and the trailer.

---

## Self-review (plan author)

- **Spec coverage:**

  | Spec | Tasks |
  |---|---|
  | §10.1 sources | 2, 5 (DHCP); 6 (SNMP) |
  | §10.2 table | 1 |
  | §10.3 rules | 5–7 (every rule); 8 ("data terakhir") |
  | §10.4 pools | 2, 5 |
  | §11.1 credentials and pin | 1–4 |
  | §11.2 `dhcp_pool_usage` | 10 |
  | §12 UI | 3, 4, 8, 9, 10 |
  | §13 permissions | API tests in 3, 4, 7, 10 |
  | §14 privacy | retention 7; isolation 7; search audit 7; pin-reset audit 4; secrets 1, 3 |
  | §15 tests | the named tests above |
  | §17 unknowns | real-router checklist in the README (Task 11); hidden hotspot time (Task 6) |

- **Type names:** the following match the tasks that consume them:
  - `store.ClientSeen`, `ClientSync`, `ClientSource`, `Client`, `ClientQuery`;
  - `routeros.Config{Addr, User, Password, Plain, Pin, Timeout}`;
  - `clients.Collector`, `PoolOutcome`, `PoolUsage`, `Feed`, `RunPurge`;
  - `Server.CollectNow func(context.Context, int64) error` and `Collector.CollectNow`;
  - `Engine.HandlePools` and `ReconcilePools`.
- **Review Focus:** each of its five items names its pinning test inside a task.
