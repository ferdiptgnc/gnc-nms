# Stage 2a: New UI and NOC Features From Existing Data — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the whole web UI with the approved design and ship the NOC features that need no new data collection:
- new shell (rail, top bar, global search, bell, customer select);
- every page converted;
- port faceplate, sensor strip and chart markers;
- root cause and acknowledgement on alerts;
- network map built from parent relationships;
- cross-customer parents set by staff;
- NOC wall mode.

**Architecture:**
- Backend additions are small and scoped:
  - sliding sessions;
  - parent rules (cross-tenant, cycle check, masking);
  - alert enrichment (`held_devices`, `acked_by_name`);
  - a thresholds endpoint;
  - global search;
  - batched sparklines;
  - "busiest ports" on the dashboard;
  - a topology endpoint backed by a pure `internal/topology` builder and a `map_layouts` table.
- The web keeps React 19 + plain CSS. Pure logic sits in `.ts` modules with `node --test` tests:
  - port layout;
  - map model;
  - chart marks;
  - action ordering;
  - search navigation;
  - NOC rotation.

  Components render those modules' output.

**Tech Stack:**
- Go (module `gncnms`, chi/v5, pgx/v5), PostgreSQL 16, VictoriaMetrics.
- React 19 + TypeScript + Vite, uPlot.
- New web deps: `@tabler/icons-react`, `@fontsource/ibm-plex-sans`, `@fontsource/ibm-plex-mono`, `@dagrejs/dagre`.
- Playwright for screenshots.

**Spec:** `docs/superpowers/specs/2026-12-23-tahap2-tampilan-advance-design.md`. It covers sections 1–9, 12.1, 13, 14 and 15 for the 2a parts. Mockups are in `docs/superpowers/specs/assets/2026-12-23-tahap2/`.

**Branch:** `tahap2-tampilan-advance` (already exists, holds the spec).

## Global Constraints

**Colours** (spec §6)
- Page `#F3F5F8`.
- Panel `#FFFFFF` with 1px border `#E3E8EE`, radius 10. Controls radius 8.
- Rail `#0B2545`. Primary action `#0B7A72`.
- Text `#101828` / `#344054` / `#5E6B7D`.
- Status:
  - down `#D92D20`, text `#B42318`, background `#FEF3F2`;
  - warning `#F79009`, text `#B54708`, background `#FFFAEB`;
  - up `#17B26A`, text `#067647`;
  - unreachable `#98A2B3`, text `#475467`.
- Chart series, in this fixed order: `#257de0`, `#f47230`, `#00b894`, `#6a4ce2`, `#ee7fac`.
- NOC dark theme:
  - background `#07111F`;
  - panel `#0F1E33`, border `#1C2F4B`;
  - text `#E6EDF7`, muted text `#8EA3BF`;
  - charts `#338ced` and `#e76624`.

**Typography and icons**
- Type: IBM Plex Sans 400/500/600/700 for all text. IBM Plex Mono only for IP, MAC, interface names and timers.
- Type scale: 12, 13, 14, 16, 20, 24, 40 (40 only on the NOC screen).
- Icons: Tabler outline, stroke 1.75, size 18 in the rail and 16 in buttons.
- Icons always sit next to a label. Icon-only buttons need an `aria-label` and a tooltip.

**Layout and style**
- Pages use the full width with 32 px padding. Forms use a two-column grid inside a panel.
- No shadows, except on floating menus and tooltips.
- No all-caps labels, no gradients, no emoji.
- Breakpoints:
  - ≥1280 px: full layout.
  - 768–1279 px: rail collapses to icons.
  - <768 px: rail becomes a drawer.
- Tabs never show a scrollbar; overflowing tabs go into a "Lainnya" menu.
- Accessibility:
  - visible keyboard focus;
  - AA contrast;
  - every action reachable by keyboard;
  - `prefers-reduced-motion` respected;
  - status never shown by colour alone.

**Copy and i18n**
- Sentence case, plain verbs. A disabled button always shows its reason next to it.
- Every new UI string goes into `web/src/i18n/id.ts` and `web/src/i18n/en.ts` (the type checker enforces equal keys). Indonesian is canonical.

**Dependencies**
- Allowed new web deps are only the four named above.
- Remove `@fontsource/barlow` and `@fontsource-variable/jetbrains-mono`.
- Install with `npm install --ignore-scripts`.

**Backend rules**
- Every new endpoint filters by the caller's `store.Scope`. Every new endpoint gets a scope test in the style of `internal/api/api_test.go`.
- Panels that need 2b–2d data are not rendered in 2a: availability segment, availability panel, forecast panel, neighbours. Never show empty or fake data.
- Code and comments in English.

**Commits**
- Commit by path: `git add -- <paths> && git commit -q -m "<msg>" -- <paths>`.
- Every commit message ends with:

  ```
  Co-Authored-By: <the attribution line your harness gives>
  Claude-Session: https://claude.ai/code/session_012xMYtvuSQGaAT8uMtnpxyd
  ```

## Decisions this plan makes

- **Cross-customer parents** (spec §9.4).
  - The spec says "staf GNC (platform_admin, noc)", but `noc` has no device write access at all (`auth.CanWrite`). Write access is not widened.
  - So only `platform_admin` can set a parent from another tenant. The `noc` part of the rule is moot until `noc` can edit devices.
- **Parent masking.**
  - When the parent's tenant is outside the caller's scope, the device JSON carries `"parent_id": null, "parent_outside_scope": true`.
  - An update from such a caller that sends `parent_id: null` keeps the stored parent.
  - Sending any other `parent_id` is refused with 400 "Perangkat induk dipasang oleh tim GNC dan tidak bisa diganti". The spec says a tenant_admin may neither remove nor replace it.
  - The form disables the parent picker in this case and shows the note.
- **Root-cause fields.**
  - `device_down` alerts gain `held_devices: [{id, hostname}]` (in the caller's scope) and `held_hidden: <count outside scope>`.
  - `acked_by_name` is added next to the existing `acked_by_email`.
- **Busiest links.**
  - "Link tersibuk" ranks by utilisation, `GREATEST(in_bps,out_bps)/speed_bps` for ports with `speed_bps > 0`.
  - It comes from a new `busiest_ports` field on `GET /dashboard` (top 5).
- **Sparklines endpoint.**
  - `GET /api/v1/devices/sparklines?ids=1,2,3&kind=rtt&range=24h` returns `{"1": [[ts,v],...], ...}`.
  - At most 100 ids. Ids outside the scope are silently dropped.
  - Kinds: `rtt`, `cpu`, `memory`.
- **Global search audit.** When client results are included for `noc` or `platform_admin`, the search is audited exactly like `GET /clients` (stage 1c rule).
- **Map layout keys.** `all` for "Semua pelanggan", `tenant:<id>` for one customer.
  - Node position keys: `d:<deviceId>` and `s:<siteKey>`.
  - Site key: `<tenantId>|<location or "">`.
- **Live indicator.** `live.ts` exposes `"live" | "reconnecting" | "down"`:
  - `reconnecting` is the state after an error, while `EventSource` retries;
  - `down` is the state after 30 s without reopening.
- **Routes.** `/map` (Peta jaringan) and `/noc` (layar NOC). The rail shows "Laporan" only from 2b.
- **Default port on the device Ringkasan tab.** The physical port with the highest utilisation.
- **NOC screens in 2a.** Ringkasan and Peta, so "Layar X dari 2". 2b adds screen 3.
- **"Port aktif" tile.** It shows its value and admin-down note without a sparkline. No stored series counts physical ports only, and a line over all interfaces would contradict the number beside it. The other five tiles have 24-hour sparklines.
- **Held-device wording.** A device with `status_reason = parent_down` whose parent is outside the viewer's scope shows "Induk di luar cakupan Anda sedang down" instead of the usual parent wording. This applies in the device header, the device list status cell and the map side panel. Status reasons are codes (`internal/status`), so no name leaks from the backend.

## Review Focus

1. A tenant viewer whose device sits behind a GNC core must never receive the core's name, IP, status detail or id:
   - in `GET /devices/{id}`, `GET /topology` and alert `held_devices`;
   - in search results;
   - in the NOC tiles.

   Tests: Task 1, Task 2, Task 4.
2. Saving the device form as a `tenant_admin` must not clear a cross-tenant parent set by staff. Test: Task 1.
3. Ports whose names do not parse must still show:
   - MikroTik `ether1`, Juniper `ge-0/0/0`, Fortinet `port1`, Aruba `bond0`;
   - stacks with `Gi2/0/1`;
   - more than 96 ports.

   The faceplate falls back to a table instead of dropping ports. Test: Task 10.
4. The map must stay usable with 0 devices, with devices that have no location, and with 300 devices (collapse rule). Test: Task 7.
5. A NOC screen left open for days must not log out while in use, and must not leak timers or listeners across screen rotations. Tests: Task 1 (sliding session), Task 13 (rotation state).

---

### Task 1: Sliding sessions and parent rules

**Files:**
- Modify: `internal/auth/session.go`
- Modify: `internal/store/devices.go`
- Modify: `internal/api/devices.go`
- Test: `internal/auth/session_test.go`, `internal/store/devices_test.go`, `internal/api/api_test.go`

**Interfaces:**
- Produces:
  - `store.Device.ParentOutsideScope bool` (`json:"parent_outside_scope"`, not a DB column).
  - `(*store.Devices).Create(ctx, sc Scope, d Device, opt WriteOpts)` and `(*store.Devices).Update(ctx, sc Scope, d Device, opt WriteOpts)`, where `type WriteOpts struct{ CrossTenantParent bool }`.
  - `store.ErrParentCycle` (wrapped `ErrInvalid`, so the API answers 400 "perangkat induk membentuk lingkaran").

- [ ] **Step 1: Write the failing tests**
  - `TestSessionLookupSlides`:
    1. Create a session.
    2. `UPDATE sessions SET expires_at = now() + interval '1 day'`.
    3. `Lookup`.
    4. Assert `expires_at` is between `now()+SessionTTL-1min` and `now()+SessionTTL+1min`.

    Then set `expires_at = now() + SessionTTL - interval '30 minutes'`, `Lookup`, and assert the value is unchanged. It is renewed at most once per hour.
  - `TestDeviceParentCrossTenant`:
    - parent in tenant B, device in tenant A, `WriteOpts{}` → `ErrInvalid`;
    - the same with `WriteOpts{CrossTenantParent: true}` → ok.
  - `TestDeviceParentCycle`: A←B (B's parent is A); setting A's parent to B returns `ErrParentCycle`. A three-step chain is also rejected.
  - API, `TestParentMasking`:
    1. platform_admin sets the cross-tenant parent of the demo device.
    2. tenant_viewer of tenant A: `GET /devices/{id}` has `parent_id` null and `parent_outside_scope` true.
    3. tenant_admin of A: `PATCH` with `parent_id: null`; then the platform_admin `GET` still shows the original parent id.
    4. tenant_admin of A: `PATCH` with `parent_id: <device in B>` → 400.
    5. tenant_admin of A: `PATCH` with `parent_id: <another device in A>` while the staff-set parent is in B → 400, and the stored parent is unchanged.

- [ ] **Step 2: Run them to verify they fail**

  Run: `bash scripts/dev-db.sh && go test -count=1 ./internal/auth ./internal/store ./internal/api -run 'SessionLookupSlides|DeviceParent|ParentMasking'`

  Expected: FAIL. The `WriteOpts` and `ErrParentCycle` identifiers are undefined, and the session test sees an unchanged expiry.

- [ ] **Step 3: Implement**
  - `Sessions.Lookup`: after a valid lookup, `UPDATE sessions SET expires_at = now() + $ttl WHERE token_hash=$1 AND expires_at < now() + $ttl - interval '1 hour'`.
  - `checkRefs`: the parent must exist, `id <> self`, and (same tenant or `opt.CrossTenantParent`). Then run the cycle check:

    ```sql
    WITH RECURSIVE up(id, parent_id) AS (
      SELECT id, parent_id FROM devices WHERE id = $parent
      UNION SELECT d.id, d.parent_id FROM devices d JOIN up ON d.id = up.parent_id)
    SELECT EXISTS(SELECT 1 FROM up WHERE id = $self)
    ```
  - API `create`/`updateDevice`: `opt.CrossTenantParent = p.User.Role == auth.RolePlatformAdmin`.
    - In `updateDevice`, when the stored parent belongs to a tenant outside `p.Scope`: an incoming nil `ParentID` keeps the stored parent, and any other value is refused with the 400 above.
    - A helper `maskParent(p, *Device)`, applied on every device response (list, get, create, update), nulls `ParentID` and sets `ParentOutsideScope` when the parent's tenant is not allowed by the caller's scope. `Devices.List`/`Get` select the parent's `tenant_id` as `parent_tenant_id` (unexported field) for this.

- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command, then `go test -count=1 ./...`.

  Expected: PASS, and the full suite stays green.

- [ ] **Step 5: Commit** with message `api: sliding sessions, cross-tenant parents for staff, parent cycle check`.

### Task 2: Alert root cause and thresholds endpoint

**Files:**
- Modify: `internal/store/alerts.go`, `internal/store/devices.go`
- Modify: `internal/api/config.go` (listAlerts)
- Create: `internal/alerting/thresholds.go`, `internal/api/thresholds.go`
- Modify: `internal/api/server.go`
- Test: `internal/alerting/thresholds_test.go`, `internal/store/devices_test.go`, `internal/api/api_test.go`

**Interfaces:**
- Produces:
  - `store.Alert.AckedByName *string` (`json:"acked_by_name"`), `HeldDevices []HeldDevice` (`json:"held_devices"`), `HeldHidden int` (`json:"held_hidden"`).
  - `type HeldDevice struct{ ID int64 `json:"id"`; Hostname string `json:"hostname"`; TenantID int64 `json:"-"` }`.
  - `(*store.Devices).HeldBehind(ctx, rootIDs []int64) (map[int64][]HeldDevice, error)`: unscoped. It returns the descendants via `parent_id` (recursive) whose `status='unreachable'`, keyed by root.
  - `alerting.Thresholds(rules []store.Rule, d store.Device) map[string]float64`, with keys `if_util_high`, `cpu_high`, `mem_high`, `temp_high`. The lowest threshold among the enabled rules that apply (`appliesTo`) wins.
  - `GET /api/v1/devices/{id}/thresholds` returns `{"if_util_high": 90, ...}`, keys present only when a rule applies.

- [ ] **Step 1: Write the failing tests**
  - `TestThresholdsLowestApplicableWins`:
    - rules `if_util_high` 90 (all devices) and 80 (tag `core`); device tagged `core` → 80; untagged device → 90;
    - a disabled rule is ignored;
    - `port_down` never appears.
  - `TestHeldBehindRecursive`: root R → A → B, with A and B unreachable and C (child of R) up. The result for R is {A, B}.
  - API `TestAlertHeldDevicesScoped`:
    - root in tenant B (GNC), held children in A and B;
    - platform_admin sees both;
    - tenant_viewer of A, listing alerts, does not see the B root alert at all;
    - a `device_down` alert of a root in A with one child in B: A's viewer sees `held_devices` without the B child and `held_hidden: 1`.
  - API `TestThresholdsEndpointScope`: a viewer of A asking for a device of B → 404.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/alerting ./internal/store ./internal/api -run 'Thresholds|HeldBehind|AlertHeldDevices'`

  Expected: FAIL (undefined).

- [ ] **Step 3: Implement**
  - Alerts `List`/`Get`: `LEFT JOIN users u ON u.id=a.acked_by`, selecting `u.name AS acked_by_name`.
  - `listAlerts`:
    1. Collect the `device_id` values of open `device_down` alerts.
    2. Call `HeldBehind` once.
    3. Split each list by `p.Scope.Allows(TenantID)` into `held_devices` / `held_hidden`.
  - Register the route next to `/devices/{id}/sensors`. It uses `s.device()` for the scope check and `Store.Rules.Enabled(tenant)`.

- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `api: alert root cause, acked_by_name, device thresholds`.

### Task 3: Global search, batched sparklines, busiest ports

**Files:**
- Create: `internal/api/search.go`
- Modify: `internal/store/devices.go`, `internal/store/tenants.go`, `internal/store/ports.go`
- Modify: `internal/api/devices.go` (dashboard, sparklines), `internal/api/server.go`
- Modify: `internal/metrics/vm.go`, plus the test fakes of `Grapher`
- Test: `internal/api/search_test.go`, `internal/metrics/vm_test.go`, `internal/store/ports_test.go`

**Interfaces:**
- Produces:
  - `GET /api/v1/search?q=` returns `{"devices":[{id,hostname,ip,status,tenant_name,location}], "clients":[{id,device_id,mac,ip,name,device_name}], "tenants":[{id,name}]}`.
    - At most 8 per group. `q` shorter than 2 characters → all groups empty.
    - The `tenants` group only for staff.
  - `(*store.Devices).Search(ctx, sc, q string, limit int) ([]Device, error)`: matches `hostname`, `ip`, `sys_name` (ILIKE, escaped like `likeEscaper`).
  - `(*store.Tenants).Search(ctx, sc, q string, limit int) ([]Tenant, error)`.
  - `(*store.Ports).Busiest(ctx, sc, limit int) ([]Port, error)`: ordered by `GREATEST(in_bps,out_bps)/speed_bps DESC`, `speed_bps>0`, `oper_status=1`.
  - `dashboardResponse.BusiestPorts []store.Port` (`json:"busiest_ports"`, 5 items).
  - `Grapher` gains `Sparklines(ctx, deviceIDs []int64, kind string, start, end time.Time, step time.Duration) (map[int64][][2]float64, error)`. Kinds `rtt`→`gnc_icmp_rtt_ms`, `cpu`→`avg by (device)(gnc_cpu_percent)`, `memory`→`gnc_mem_used_percent`. One query with `device=~"1|2|3"`.
  - `GET /api/v1/devices/sparklines?ids=&kind=&range=24h` (step from `metrics.RangeFor`).

- [ ] **Step 1: Write the failing tests**
  - `TestSearchScopedGroups`:
    - viewer of A searching "core" gets only A devices, and no `tenants` key content;
    - staff gets tenants;
    - `q="a"` → empty groups;
    - a MAC query returns a client.
  - `TestSearchAuditsStaffClients`: an audit row with action `client.search` exists after a staff search whose result includes clients.
  - `TestSparklinesDropsOutOfScope`: the fake Grapher records the ids it was asked for; a viewer passing an id from B gets it dropped; passing 101 ids → 400.
  - `TestBuildSparklineQuery`: kind `rtt` with ids [3,7] produces exactly `gnc_icmp_rtt_ms{device=~"3|7"}`; an unknown kind returns an error.
  - `TestPortsBusiestByUtilisation`: a 1 Gbps port at 500 Mbps ranks above a 10 Gbps port at 2 Gbps; speed 0 is excluded.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/api ./internal/metrics ./internal/store -run 'Search|Sparkline|Busiest'`

  Expected: FAIL.

- [ ] **Step 3: Implement** per the Interfaces. Reuse `Clients.Search` with `ClientQuery{Q: q, Limit: 8}` and the existing audit helper used by `searchClients`.

- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `api: global search, batched sparklines, busiest ports`.

### Task 4: Topology builder and map layouts

**Files:**
- Create: `internal/topology/topology.go`, `internal/topology/topology_test.go`
- Create: `internal/db/migrations/0009_map_layouts.sql`
- Create: `internal/store/maplayouts.go` (register `MapLayouts` in `store.New`)
- Create: `internal/api/topology.go`
- Modify: `internal/api/server.go`
- Test: `internal/api/topology_test.go`

**Interfaces:**
- Produces (2d extends these, so keep the names):

  ```go
  package topology
  type Node struct {
      ID string `json:"id"`              // "d:<deviceId>" or "ext:gnc"
      DeviceID int64 `json:"device_id,omitempty"`
      Name, IP, Status, Reason, Vendor, Model string // json snake_case
      TenantID int64; TenantName string
      Site string `json:"site"`          // site key
      RTTms float64 `json:"rtt_ms"`
      External bool `json:"external"`
  }
  type Site struct{ Key, Label string; TenantID int64 }
  type Edge struct {
      ID, From, To string
      Kind string      // "parent" now; 2d adds "lldp" | "cdp" | "mndp"
      FromPort, ToPort string
      Status string    // "up" | "down" | "stale"
      Util *float64    // nil when unknown
      SpeedBps int64; InBps, OutBps float64
  }
  type Graph struct{ Nodes []Node; Edges []Edge; Sites []Site }
  func Build(devices []store.Device, parents map[int64]store.Device, sc store.Scope, multiTenant bool) Graph
  ```

  - All `Node`, `Site`, `Edge` and `Graph` fields serialise in snake_case (`device_id`, `tenant_name`, `from_port`, `speed_bps`, `in_bps`, …).
  - `parents` holds every parent referenced by `devices`, including out-of-scope ones loaded unscoped.
  - Out-of-scope parents collapse into one node `ext:gnc`, named "Jaringan GNC". Its `Status` is `down` when any hidden parent is down or unreachable, else `""`. It has no IP, vendor or model.
  - Site label: the location, or "Tanpa lokasi". When `multiTenant`, it is `"<tenant>, <location>"`.
  - Migration:

    ```sql
    CREATE TABLE map_layouts (
      scope_key TEXT PRIMARY KEY,
      positions JSONB NOT NULL DEFAULT '{}',
      updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
      updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
    );
    ```
  - `(*store.MapLayouts).Get(ctx, key string) (map[string][2]float64, error)` and `Put(ctx, key string, pos map[string][2]float64, userID int64) error`.
  - `GET /api/v1/topology?tenant=` returns `{nodes, edges, sites, positions, layout_key, can_edit_layout}`.
  - `PUT /api/v1/topology/layout` takes `{layout_key, positions}`.
    - `platform_admin`/`noc`: `all`, or `tenant:<id>` in scope.
    - `tenant_admin`: only `tenant:<own>`.
    - Others: 403.
    - At most 2000 positions, finite numbers.

- [ ] **Step 1: Write the failing tests**
  - `TestBuildParentEdges`: three devices with parent links make two `parent` edges with `Status` `up`, or `down` when either end is down.
  - `TestBuildHidesOutOfScopeParent`:
    - a device in A with a parent in B, built with a scope of {A}, gives a node `ext:gnc` with `External` true and empty Name, IP, Model, Vendor;
    - Status is `down` when the parent is down;
    - the parent's device id appears nowhere in the output (marshal to JSON and assert the id string is absent).
  - `TestBuildSiteLabels`: an empty location → "Tanpa lokasi"; `multiTenant` → "PT A, Gudang".
  - `TestBuildEmpty`: no devices → empty slices, not nil (JSON `[]`).
  - API `TestTopologyLayoutPermissions`:
    - viewer PUT → 403;
    - tenant_admin PUT `all` → 403, `tenant:<own>` → 204;
    - noc PUT `all` → 204;
    - 2001 positions → 400;
    - GET returns the saved positions for the key.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/topology ./internal/api -run 'Build|TopologyLayout'`

  Expected: FAIL (package missing).

- [ ] **Step 3: Implement** per the Interfaces.
  - The handler loads `Devices.List(viewScope)`, then the missing parents with `ByID` (unscoped).
  - `multiTenant` = the caller's scope covers more than one tenant and no `?tenant=` was given.
  - `layout_key`: `all` or `tenant:<id>`.

- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `api: topology from parent links, saved map layouts`.

### Task 5: Design system foundation

**Files:**
- Modify: `web/package.json`, `web/package-lock.json`
- Create:
  - `web/src/styles/tokens.css`, `base.css`, `controls.css`, `panels.css`, `shell.css`, `print.css`;
  - `web/src/components/icons.ts`;
  - `web/src/components/ui/Panel.tsx`, `Select.tsx`, `Menu.tsx`, `Tooltip.tsx`, `Segmented.tsx`, `StatusStrip.tsx`, `Sparkline.tsx`, `Breadcrumb.tsx`;
  - `web/src/components/ui/tabsFit.ts` and `tabsFit.test.mjs`.
- Modify: `web/src/components/ui.tsx` (restyle existing exports, re-export the new ones), `web/src/theme.ts`, `web/src/main.tsx` (import the new CSS after `styles.css`)
- Modify: `DESIGN.md` (full rewrite)

**Interfaces:**
- Produces:
  - `Panel({title, sub?, actions?, children, flush?})`.
  - `Select<T>({id, value, onChange, options: {value:T; label:string; icon?:ReactNode; group?:string}[], placeholder?, searchable?})`: a listbox with keyboard support. It replaces native selects everywhere.
  - `Menu({trigger, items: {label, icon?, onSelect, danger?}[]})`.
  - `Tooltip({label, children})`.
  - `Segmented<T>({value, onChange, items: {id:T; label:string; count?:number; status?:Status}[]})`.
  - `StatusStrip({items: {key, label, value, note?, status?, icon?, href?}[]})`.
  - `Sparkline({points: [number,number][], w, h, color?})`, which reuses `sparkPath`.
  - `Breadcrumb({items: {label, to?}[]})`.
  - `Tabs` keeps its signature. Overflow uses `fitTabs(widths: number[], available: number, moreWidth: number): {visible: number}` from `tabsFit.ts`.
  - `icons.ts` re-exports the Tabler icons used, under stable local names. Icon names in the mockup:
    - `IconLayoutDashboard`, `IconServer2`, `IconMap2`, `IconAlertTriangle`, `IconListSearch`, `IconFileReport`;
    - `IconAdjustmentsHorizontal`, `IconSend`, `IconKey`, `IconBuilding`, `IconTopologyStar3`, `IconUsers`;
    - `IconSearch`, `IconBell`, `IconChevronDown`, `IconLayoutSidebarLeftCollapse`, `IconPlus`, `IconRadar2`, `IconRefresh`, `IconDotsVertical`, `IconDeviceTv`.
  - `theme.ts`: `colors`, `statusColors` and `seriesColors` hold the Global Constraints values. A new export `nocColors` holds the dark values.

- [ ] **Step 1: Write the failing test** `tabsFit.test.mjs`:
  - `fitTabs([80,80,80], 300, 60)` → `{visible:3}`;
  - `fitTabs([80,80,80,80], 300, 60)` → `{visible:2}` (2×80 + 60 ≤ 300, and 3×80 + 60 > 300);
  - `fitTabs([], 100, 60)` → `{visible:0}`.

- [ ] **Step 2: Run it to verify it fails**

  Run: `cd web && npm test`

  Expected: FAIL (cannot find module `tabsFit.ts`).

- [ ] **Step 3: Implement**
  1. `cd web && npm install --ignore-scripts @tabler/icons-react @fontsource/ibm-plex-sans @fontsource/ibm-plex-mono @dagrejs/dagre && npm uninstall @fontsource/barlow @fontsource-variable/jetbrains-mono`.
  2. Add the tokens as CSS variables, the components, and `fitTabs`.
  3. Rewrite `DESIGN.md` to the spec §6 values. Include an anti-template checklist:
     - no identical card grids;
     - no all-caps eyebrows;
     - no gradients;
     - no "A · B" meta strings;
     - no monospace outside IP/MAC/interface/timers;
     - a reason next to every disabled button.

- [ ] **Step 4: Verify**

  Run: `cd web && npm test && npm run typecheck && npm run build`

  Expected: all pass, and the build output contains no Barlow or JetBrains font files.

- [ ] **Step 5: Commit** with message `web: design tokens, Plex fonts, Tabler icons, shared UI kit`.

### Task 6: Application shell

**Files:**
- Create: `web/src/components/shell/Rail.tsx`, `TopBar.tsx`, `GlobalSearch.tsx`, `Bell.tsx`, `UserMenu.tsx`, `CustomerSelect.tsx`
- Create: `web/src/components/shell/searchNav.ts` and `searchNav.test.mjs`
- Modify: `web/src/components/Layout.tsx`, `web/src/live.ts`, `web/src/api.ts`, `web/src/i18n/id.ts`, `web/src/i18n/en.ts`

**Interfaces:**
- Consumes:
  - `GET /search` (Task 3);
  - `GET /alerts?state=open&limit=10`;
  - `useSession().tenant/setTenant`.
- Produces:
  - `useLiveStatus(): "live" | "reconnecting" | "down"` in `live.ts`. `useLiveState()` stays as a wrapper returning `status === "live"`.
  - `flattenResults(r: SearchResult): {group, index, href}[]` and `moveSelection(current: number, delta: 1 | -1, total: number): number`, which wraps around.
  - Rail collapse is stored in `localStorage["gnc.rail"] = "collapsed" | "open"`.

- [ ] **Step 1: Write the failing test** `searchNav.test.mjs`:
  - `moveSelection(0,-1,5)` → 4;
  - `moveSelection(4,1,5)` → 0;
  - `moveSelection(0,1,0)` → -1.

  `flattenResults` orders devices, then clients, then tenants, with hrefs `/devices/12`, `/clients?q=<mac>` and `/devices?tenant=3`.

- [ ] **Step 2: Run it to verify it fails**

  Run: `cd web && npm test`. Expected: FAIL.

- [ ] **Step 3: Implement**

  Shell per spec §7 and the mockups:
  - **Rail.** Groups Pemantauan / Pengaturan / Administrasi. The Alert badge counts unacknowledged alerts. "Ciutkan menu" sits at the bottom.
  - **Search.** Ctrl K or `/` focuses it, Esc closes it. It debounces at 200 ms.
  - **Live indicator.** Shows "Langsung", "Menyambung ulang" or "Terputus".
  - **Customer select.** Only staff see it; the select replaces the old filter. Others see their tenant name.
  - **Bell.** Opens a panel with the 10 newest alerts and a "Semua alert" link.
  - **Avatar menu.** Profil, Bahasa (id/en), Keluar.

  The breakpoints follow the Global Constraints.

- [ ] **Step 4: Verify**

  Run: `cd web && npm test && npm run typecheck && npm run build`, then `GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start`, and screenshot `/` at 1920×1080 and 1366×768 with `node scripts/ui-smoke.mjs`.

  Expected: tests pass, and the shell matches the mockup's rail and top bar.

- [ ] **Step 5: Commit** with message `web: new shell with rail, global search, bell and customer select`.

### Task 7: Network map component and page

**Files:**
- Create: `web/src/components/map/mapModel.ts`, `mapModel.test.mjs`, `NetworkMap.tsx`, `MapSidePanel.tsx`, `web/src/styles/map.css`
- Create: `web/src/pages/NetworkMap.tsx`
- Modify: `web/src/main.tsx` (route `/map`), `web/src/api.ts` (topology types), i18n files

**Interfaces:**
- Consumes: `GET /topology`, `PUT /topology/layout` (Task 4).
- Produces:
  - `buildModel(t: Topology): MapModel`.
  - `layout(m: MapModel, saved: Record<string,[number,number]>): Positioned`: dagre, `rankdir: "TB"`, compound sites. Saved positions override computed ones. A new node without a saved position is placed by dagre next to its neighbours.
  - `collapse(m: Positioned, threshold = 60, expanded: Set<string> = new Set()): Positioned`:
    - when the node count is above the threshold, each site not in `expanded` becomes one node, with `status` set to the worst status and a `count`;
    - clicking a collapsed site adds it to `expanded`;
    - zooming in past 1.5× expands every site in view.
  - `edgeStyle(e: Edge, mode: "status" | "util" | "latency"): {color, dashed, label?}`:
    - util bins `<50` green, `50–80` amber, `≥80` red;
    - `parent` edges thin;
    - `down`/`stale` dashed grey.
  - `nodeRing(n, mode)`: latency bins `<10`, `10–50`, `>50` ms.
  - `<NetworkMap topology mode editable onSelect compact?/>`. `compact` is the dashboard panel: not editable, fitted to the panel.

- [ ] **Step 1: Write the failing tests** `mapModel.test.mjs`:
  - `buildModel` of an empty topology → 0 nodes, and `layout` does not throw.
  - Devices without a location all go to site "Tanpa lokasi".
  - 300 nodes in 6 sites → `collapse` returns 6 nodes, with counts summing to 300 and the worst status kept (`down` beats `warning` beats `up`).
  - 59 nodes → unchanged.
  - Saved positions win over dagre's positions for the same key.
  - `edgeStyle` util 79.9 → amber, 80 → red, `Util` null → grey without a label.

- [ ] **Step 2: Run them to verify they fail**

  Run: `cd web && npm test`. Expected: FAIL.

- [ ] **Step 3: Implement**

  SVG map per spec §12.1:
  - site boxes, nodes with a status ring, an icon by vendor or type and a label;
  - pan and zoom (mouse, trackpad), +/− buttons and "Pas ke layar";
  - search to focus;
  - Status / Utilisasi / Latensi segments. Hide Utilisasi while no edge has `util`.
  - Side panel:
    - for a node: status, IP, model, uptime, open alerts and a link to the device;
    - for an edge: both ends, ports, speed, in/out, utilisation and data source.
  - "Atur tata letak" mode when `can_edit_layout`: drag nodes and site boxes, then Simpan / Batal / "Atur ulang otomatis".
  - Live status via `useLive(["device"])`; utilisation refetched every 60 s.
  - Legend.
  - The external node "Jaringan GNC" has a neutral style, no side-panel details, and is not clickable for customers.

- [ ] **Step 4: Verify**

  Run: `cd web && npm test && npm run typecheck && npm run build`. Then, in the dev stack, open `/map` as admin and as `viewer@demo.local` and take screenshots.

  Expected: tests pass; the viewer sees "Jaringan GNC" rather than a GNC device name once Task 14 seeds the cross-tenant parent.

- [ ] **Step 5: Commit** with message `web: network map with site groups, modes and saved layout`.

### Task 8: Ringkasan

**Files:**
- Modify: `web/src/pages/Dashboard.tsx`, `web/src/pages/dashboardData.ts`, `web/src/pages/dashboardData.test.mjs`, `web/src/api.ts`, i18n files

**Interfaces:**
- Consumes:
  - `GET /dashboard`, including `busiest_ports`;
  - `GET /alerts?state=open` with `held_devices`, `held_hidden` and `acked_by_name`;
  - `<NetworkMap compact/>`.
- Produces:
  - `needsAction(alerts: Alert[]): ActionRow[]`, replacing the old signature. Order:
    1. unacknowledged before acknowledged;
    2. then severity `critical` > `warning` > `info`;
    3. then oldest `started_at` first.

    `ActionRow.rootCause` is `{held: string[], hidden: number} | null`.
  - `stripItems(d: Dashboard, alerts: Alert[]): StripItem[]`. Five items in 2a: Down, Tak terjangkau, Peringatan, Up, Alert aktif. Each `href` goes to `/devices?status=…` or `/alerts`.

- [ ] **Step 1: Write the failing tests** (replace the old `needsAction` and `rackSites` tests):
  - ordering as above, with an acknowledged critical alert after an unacknowledged warning;
  - rootCause text inputs from `held_devices`/`held_hidden`;
  - `stripItems` with unreachable 1 gives a note key `dash.strip.heldNote`;
  - "Alert aktif" gives note `{acked} sudah diakui`.

- [ ] **Step 2: Run them to verify they fail**

  Run: `cd web && npm test`. Expected: FAIL.

- [ ] **Step 3: Implement**

  The page per `advance-ringkasan.png`, without the availability segment, availability panel and forecast panel (2b/2c):
  - header with a one-sentence summary and a "Mode layar NOC" button to `/noc?pelanggan=<tenant>`;
  - status strip;
  - left column: map panel with "Buka peta";
  - right column: "Perlu tindakan".

  "Perlu tindakan" rows:
  - severity badge, title, scope line and age;
  - a root-cause box: "Akar masalah: N perangkat di belakangnya ikut tak terjangkau, alertnya ditahan", plus "dan N perangkat lain" for `held_hidden`;
  - "Tangani" → `/devices/<id>`;
  - "Akui" shown when `me.can_ack`. The acknowledged state reads "Diakui {nama}, {jam}".

  Delete the rack code (`rackSites`) and its CSS.

- [ ] **Step 4: Verify**

  Run: `cd web && npm test && npm run typecheck && npm run build`, and take a dev-stack screenshot of `/`.

  Expected: tests pass; the layout matches the mockup minus the 2b/2c panels.

- [ ] **Step 5: Commit** with message `web: new Ringkasan with status strip, map and root-cause actions`.

### Task 9: Perangkat list and device form

**Files:**
- Modify: `web/src/pages/Devices.tsx`, `web/src/pages/AddDevice.tsx`, `web/src/components/DeviceForm.tsx`, `web/src/api.ts`, i18n files
- Create: `web/src/components/deviceFormData.ts`, `deviceFormData.test.mjs`

**Interfaces:**
- Consumes:
  - `GET /devices/sparklines` (Task 3);
  - the `Device.parent_outside_scope` field (Task 1).
- Produces:
  - `prefillFromQuery(q: URLSearchParams): Partial<DeviceFormValue>`. It reads `ip`, `hostname`, `tenant`, `parent`.
  - `saveBlockReason(v, t): string | null`. It returns:
    - `add.reason.tenant` "Pilih pelanggan dulu untuk menyimpan.";
    - `add.reason.ip` "Isi alamat IP dulu untuk menyimpan.";
    - null when the form can be saved.
  - `parentOptions(devices, me, tenantId): Option[]`:
    - for platform_admin, grouped by tenant name, all tenants, the current device excluded;
    - for others, only `tenantId`'s devices.

- [ ] **Step 1: Write the failing tests**
  - `prefillFromQuery` of `?ip=10.0.0.5&hostname=sw-x&tenant=3&parent=9` gives the four values; an invalid IP is ignored.
  - `saveBlockReason` order: tenant before IP.
  - `parentOptions`: a tenant_admin never sees other tenants; a platform_admin sees groups.

- [ ] **Step 2: Run them to verify they fail**

  Run: `cd web && npm test`. Expected: FAIL.

- [ ] **Step 3: Implement**
  - **List** (`dasar-perangkat.png`):
    - columns: status, nama + IP (mono), pelanggan + lokasi, vendor + model + OS, uptime, latensi 24 jam (sparkline + value from one sparklines call per page), polling terakhir, row menu;
    - search box, status segment with counts, vendor and location `Select`s, pagination of 25;
    - problem rows get the status background;
    - header buttons "Pindai subnet" and "Tambah perangkat".
  - **Form** (`dasar-tambah-perangkat.png`):
    - on the add page, tabs "Satu perangkat" and "Pindai subnet". The scan tab hosts the existing discovery form, restyled;
    - Identitas / Akses / Penempatan sections, with the explanation on the left and a two-column grid on the right;
    - "Sebelum menambah" side panel. The firewall line reads "UDP 161 dari server GNC NMS ke {IP}";
    - the disabled reason is shown next to the button;
    - When `parent_outside_scope`: the parent picker is disabled, with the note "Induk dipasang oleh tim GNC di luar cakupan Anda".

- [ ] **Step 4: Verify**

  Run: `cd web && npm test && npm run typecheck && npm run build`, and take dev-stack screenshots of `/devices` and `/devices/new`.

  Expected: tests pass; the screenshots match the mockups.

- [ ] **Step 5: Commit** with message `web: new device list and device form`.

### Task 10: Device detail, port faceplate, sensor strip, chart markers

**Files:**
- Create:
  - `web/src/components/portLayout.ts`, `portLayout.test.mjs`, `PortFaceplate.tsx`, `web/src/styles/faceplate.css`;
  - `web/src/components/chartMarks.ts`, `chartMarks.test.mjs`;
  - `web/src/components/SensorStrip.tsx`, `web/src/components/sensorStrip.ts`, `sensorStrip.test.mjs`.
- Modify: `web/src/pages/DeviceDetail.tsx`, `web/src/components/Chart.tsx`, `web/src/components/Metrics.tsx`, `web/src/api.ts`, i18n files

**Interfaces:**
- Consumes:
  - `GET /devices/{id}/thresholds` (Task 2);
  - `GET /devices/{id}/events`;
  - `GET /alerts?device=<id>&state=all&limit=200`;
  - `GET /devices/{id}/graph` (`kind=errors`, `range=24h`, lazily for the tooltip).
- Produces:
  - `isPhysical(p: Port): boolean`: ifType 6, 62 or 117, or a name prefix in `sfp`, `qsfp`, `ether`, `ge-`, `xe-`, `Gi`, `Te`, `Fa`, `Eth`, `TwentyFive`, `port`. It excludes names matching `vlan|lo|loopback|tunnel|bridge|bond|port-channel|po\d` (case-insensitive).
  - `parsePortName(name): {prefix: string, path: number[]} | null`: `"Gi1/0/48"` → `{prefix:"Gi", path:[1,0,48]}`, `"ether12"` → `{prefix:"ether", path:[12]}`, `"ge-0/0/3"` → `{prefix:"ge-", path:[0,0,3]}`.
  - `faceplate(ports: Port[]): {units: Unit[]} | null`:
    - A unit is one stack member: the first path number differs when the path length is ≥ 3.
    - A group key is prefix + path without its last number.
    - Groups with more than 4 ports render as two rows (odd on top, even below) in blocks of 12. Groups of 4 or fewer go to the right.
    - Each port's label is the last number of its path.
    - It returns `null` above 96 physical ports or when no port parses. The caller then shows the compact port table.
  - `portColor(p): "low" | "mid" | "high" | "crit" | "down" | "admin" | "unknown"`:
    - `<10` low, `10–50` mid, `50–80` high, `>80` crit (by `max(in,out)/speed`);
    - admin up and oper down → down;
    - admin down → admin;
    - speed 0 and up → unknown.
  - `marks(events, alerts, thresholds, opts: {ifIndex?: number, kind: string, speedBps?: number, from, to}): {lines: {ts, label}[], bands: {from, to}[], threshold?: {value, label}}`:
    - lines from `rebooted`, `became_down` and `became_up`;
    - bands from alerts overlapping the window. Port alerts count only when `port_id` belongs to `ifIndex`; device alerts count on all charts;
    - threshold for `traffic` = `if_util_high`/100 × speed; for `cpu`/`memory`/`temperature`, the matching rule value.
  - `sensorTiles(sensors, ports, device): Tile[]`: CPU (average), Memori, Suhu (maximum), Latensi, Packet loss, Port aktif (`"{up} dari {total}"` plus admin-down count). Tiles without data are omitted.
    - Each tile except Port aktif has a 24-hour sparkline, from `GET /devices/{id}/graph?kind=<cpu|memory|temperature|rtt|loss>&range=24h`.
  - `reasonText(device, t): string`: the status reason line. `parent_down` with `parent_outside_scope` → "Induk di luar cakupan Anda sedang down".

- [ ] **Step 1: Write the failing tests**
  - `portLayout`:
    - C2960X names `Gi1/0/1..48` + `Te1/0/1..4` → 1 unit, a 48-port group in 4 blocks of 12 with odd ports on top, and a Te group of 4 on the right;
    - `Gi1/0/1..24` + `Gi2/0/1..24` → 2 units;
    - MikroTik `ether1..ether5` + `sfp-sfpplus1` → 1 unit;
    - Fortinet `port1..port8` parses;
    - VLAN and bridge ports are excluded;
    - 97 ports → null;
    - `portColor` boundaries 9.99/10/50/80.01.
  - `chartMarks`:
    - a reboot inside the window gives one line labelled "Reboot";
    - a port alert for another ifIndex is excluded;
    - a threshold of 90 on a 1 Gbps port gives a value of 9e8 bits/s and the label "Ambang alert 90%";
    - no thresholds → `threshold` undefined.
  - `sensorStrip`: a device without temperature sensors has no Suhu tile; with 52 ports, 38 up and 2 admin down, the Port aktif tile has value "38 dari 52" and note "2 admin down".
  - `reasonText`: `parent_down` with `parent_outside_scope: true` → "Induk di luar cakupan Anda sedang down"; with false → the normal parent text.

- [ ] **Step 2: Run them to verify they fail**

  Run: `cd web && npm test`. Expected: FAIL.

- [ ] **Step 3: Implement**

  Page per `advance-detail-perangkat.png`:
  - breadcrumb Perangkat › lokasi › nama;
  - title row: name, status with duration and `reasonText`, IP (mono), customer, model + OS;
  - actions: SNMP walk, Polling sekarang, Ubah perangkat, and a menu with Hapus and Reset pin API;
  - sensor strip; clicking a tile opens the Grafik tab on that metric;
  - tabs: Ringkasan (default), Port, Grafik, Sensor, Tabel poller (when present), Klien (when present), Kejadian. The "Tetangga" tab and panel come in 2d.

  Ringkasan tab:
  - faceplate with a legend;
  - tooltip on hover or focus: name + alias, speed, out and in Mbps with %, errors and discards over 24 h fetched lazily (total = Σ value × step / 60);
  - clicking a port selects it for the traffic chart below;
  - Kejadian terbaru panel.

  `Chart.tsx` draws the marks with a uPlot `draw` hook:
  - dashed vertical lines with a top label;
  - translucent `#FEF3F2` bands;
  - a dashed `#D92D20` threshold line with its label at the left;
  - a legend showing the last values.

- [ ] **Step 4: Verify**

  Run: `cd web && npm test && npm run typecheck && npm run build`, and take a dev-stack screenshot of the Cisco simulator's device page.

  Expected: tests pass; the faceplate shows the simulator's ports.

- [ ] **Step 5: Commit** with message `web: device detail with port faceplate, sensor strip and chart markers`.

### Task 11: Alert page

**Files:**
- Modify: `web/src/pages/Alerts.tsx`, i18n files

**Interfaces:**
- Consumes: `needsAction` and the root-cause rendering from Task 8. Extract the row component from `Dashboard.tsx` into `web/src/components/AlertRow.tsx` and use it in both places.

- [ ] **Step 1: Write the failing test** in `dashboardData.test.mjs`: `filterAlerts(alerts, tab: "active" | "acked" | "resolved", q: string)`.
  - `active` = firing only;
  - `acked` = acknowledged;
  - `resolved` = resolved;
  - `q` matches the title, device name or tenant name, case-insensitive.
- [ ] **Step 2: Run it to verify it fails** with `cd web && npm test`. Expected: FAIL.
- [ ] **Step 3: Implement**
  - Tabs Aktif / Diakui / Selesai with counts.
  - Search box.
  - `AlertRow` with a running duration (updates every 30 s) and Akui.
  - `/alerts` fetches `state=all&limit=500`.
- [ ] **Step 4: Verify** with `cd web && npm test && npm run typecheck && npm run build`. Expected: pass.
- [ ] **Step 5: Commit** with message `web: alert page with tabs, root cause and acknowledgement`.

### Task 12: Remaining pages

**Files:**
- Modify:
  - `web/src/pages/Clients.tsx`, `Rules.tsx`, `Channels.tsx`, `Credentials.tsx`, `Tenants.tsx`, `Pollers.tsx`, `Users.tsx`, `Profile.tsx`, `Login.tsx`;
  - `web/src/components/PollerForm.tsx`, `RuleTemplates.tsx`, `WalkPanel.tsx`, `ClientsTab.tsx`, `PollerTables.tsx`;
  - the not-found route in `web/src/main.tsx`;
  - `web/src/styles.css`, which is deleted at the end of this task.

**Interfaces:**
- Consumes the Task 5 kit only. No behaviour changes.

- [ ] **Step 1: Write the failing test**: `web/src/styles/noLegacy.test.mjs` reads every `.tsx` under `web/src` and fails on:
  - native `<select` (all selects use `Select`);
  - the class names of the old patch-panel design: `rack`, `patch`, `jack`, `led-strip`;
  - imports of `styles.css`.

  Build the class list from the old `styles.css` selectors that no longer exist in `web/src/styles/`.
- [ ] **Step 2: Run it to verify it fails** with `cd web && npm test`. Expected: FAIL, listing the files still using native selects and old classes.
- [ ] **Step 3: Convert each page** to panels, the form grid, `Select`, `Segmented`, tables and empty states with an action.
  - Login: the GNC NMS logo on navy, the form panel on the right, and the one-line pitch `app.pitch`.
  - Delete `web/src/styles.css` and its import.
- [ ] **Step 4: Verify** with `cd web && npm test && npm run typecheck && npm run build`, then `node scripts/ui-smoke.mjs` against the dev stack. Expected: pass and no console errors.
- [ ] **Step 5: Commit** with message `web: convert remaining pages and drop the old stylesheet`.

### Task 13: NOC wall mode

**Files:**
- Create: `web/src/pages/Noc.tsx`, `web/src/pages/nocData.ts`, `nocData.test.mjs`, `web/src/styles/noc.css`
- Modify: `web/src/main.tsx` (route `/noc` inside the session provider, outside `Layout`), i18n files

**Interfaces:**
- Consumes:
  - `GET /dashboard` (`busiest_ports`);
  - `GET /alerts?state=open`;
  - `GET /devices`;
  - `GET /topology`;
  - `<NetworkMap mode="status"/>`.
- Produces:
  - `type Rotation = {screen: number, paused: boolean, total: number}`.
  - `nextScreen(r, now)`: the screen advances every 30 000 ms unless paused or pinned.
  - `parseNocQuery(q)` → `{pinned?: number, rotate: boolean, tenant?: number}`, from `?layar=`, `?putar=0`, `?pelanggan=`.
  - `orderTiles(tenants, devices)`: tenants with down first, then warning or unreachable, then by name.
  - `tileMode(deviceCount)`: `"cells"` up to 200 devices, `"bar"` above.
  - `fmtTimer(seconds)`: `"5:16:08"` / `"0:04:12"`.

- [ ] **Step 1: Write the failing tests**
  - Rotation:
    - from screen 1 of 2, after 30 s → 2, then → 1;
    - `paused` holds;
    - `pinned` 2 ignores ticks.
  - `parseNocQuery("?layar=2&putar=0&pelanggan=5")`.
  - `orderTiles` puts the tenant with a down device first.
  - `tileMode(200)` → cells, `tileMode(201)` → bar.
  - `fmtTimer(18968)` → "5:16:08".

- [ ] **Step 2: Run them to verify they fail** with `cd web && npm test`. Expected: FAIL.
- [ ] **Step 3: Implement** per `advance-layar-noc.png` and spec §9.5, using the dark tokens.
  - **Header.** Logo, the scope line ("Semua pelanggan, {n} perangkat di {m} lokasi"), "Layar X dari 2", a large clock and the date (WIB).
  - **Data.** Live updates through `useLive` (the existing SSE). Counts and alerts refetch on `device` and `alert` events, debounced to 2 s.
  - **Screen 1.**
    - Big counts.
    - Active alerts with ticking mono timers and an "Diakui" mark. A single `setInterval(1000)` drives the clock and timers; it is cleaned up on unmount.
    - Tenant tiles.
    - "Link tersibuk": 5 bars with values.
    - Event ticker.
  - **Screen 2.** Full map.
  - **Keys.** ←/→, Space, F (`requestFullscreen`).
  - **Motion.** A new alert flashes once; there is no flash under `prefers-reduced-motion`.
  - **Scope.** `?pelanggan=` sets the view scope.
- [ ] **Step 4: Verify** with `cd web && npm test && npm run typecheck && npm run build`, then take dev-stack screenshots of `/noc` at 1920×1080 and 1366×768. Expected: pass; the screenshots match the mockup layout.
- [ ] **Step 5: Commit** with message `web: NOC wall mode with rotation and busiest links`.

### Task 14: Demo data, visual check and docs

**Files:**
- Modify: `scripts/dev-seed.py`, `scripts/ui-smoke.mjs`, `README.md`

**Interfaces:**
- Consumes everything above.

- [ ] **Step 1: Update the seed.**
  - In the demo tenant, set parents: `mikrotik-edge-01`, `ruijie-dist-01` and `fortigate-hq-01` have parent `cisco-core-01`; `aruba-ap-lobby` has parent `fortigate-hq-01`.
  - Set locations to match the mockups.
  - As admin, set `router-cabang-bogor` (CV Contoh Jaya) to parent `cisco-core-01` (cross-tenant).
  - The seed stays idempotent.
- [ ] **Step 2: Extend `ui-smoke.mjs`.**
  - Visit `/`, `/devices`, `/devices/new`, `/devices/<cisco>`, `/map`, `/alerts`, `/clients`, `/rules`, `/channels`, `/credentials`, `/tenants`, `/pollers`, `/users`, `/profile` and `/noc` at 1920×1080 and 1366×768, and save the screenshots to `.dev/screens/`.
  - Fail on console errors.
  - As `viewer@demo.local`, assert that `/map` and `/noc` contain no text "cisco-core-01" when the viewer's tenant is CV Contoh Jaya. Add a viewer user for CV Contoh Jaya in the seed for this.
- [ ] **Step 3: Run it.**

  Run: `GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start && node scripts/ui-smoke.mjs`

  Expected: exit 0, and 30 screenshots.
- [ ] **Step 4: Visual check.**
  - Open each screenshot next to its mockup.
  - Run the `DESIGN.md` anti-template checklist.
  - Fix deviations in the owning files.
  - Re-run Step 3. Expected: exit 0.
- [ ] **Step 5: Final verification.**
  - Run: `make unit && cd web && npm test && npm run typecheck && npm run build`. Expected: all pass.
  - Update `README.md` with a screenshot list and a short note on `/noc` and sliding sessions.
  - Commit with message `dev: seed parents, extend UI smoke, document stage 2a`.
