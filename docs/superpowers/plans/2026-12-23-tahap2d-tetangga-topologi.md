# Stage 2d: Neighbours and Physical Topology Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Learn who is cabled to whom, from LLDP, CDP and MikroTik neighbour tables. Draw those links on the network map, with port names, link status and utilisation. List each device's neighbours, with a one-click "Pantau" for neighbours that are not monitored yet.

**Architecture:**
- **Collector.** A new `internal/neighbors` package runs every `GNC_TOPOLOGY_INTERVAL`. It walks the LLDP-MIB, CISCO-CDP-MIB and MIKROTIK-MIB neighbour tables, or uses the RouterOS API `/ip/neighbor` when the device has a RouterOS credential. It parses them with pure functions and resolves local ports.
- **Matching.** A pure matcher ties each neighbour to a monitored device and port, using one index built from every active device. Rows go into `neighbors`.
- **Map.** The 2a topology builder gains a merge step that turns neighbour rows into physical edges. Utilisation comes from the ports table, which already holds live `in_bps`/`out_bps`.

**Tech Stack:**
- Go: gosnmp through `internal/snmpx`, go-routeros/v3 through `internal/routeros`, pgx/v5, chi/v5.
- React 19 + TypeScript.
- snmpsim for integration data.

**Spec:** `docs/superpowers/specs/2026-12-23-tahap2-tampilan-advance-design.md`, §12.2 for neighbours. §12.1 (map modes), §13 and §14 also apply.

**Depends on:** the 2a plan, merged on the branch:
- `internal/topology` (`Node`, `Edge`, `Graph`, `Build`);
- the map component with its Utilisasi mode;
- device detail tabs.

It also needs the stage 1c RouterOS credential and client.

## Global Constraints

Everything in the 2a plan's Global Constraints applies. In addition:

**OIDs**

| Table | OID | Columns used |
|---|---|---|
| `lldpRemTable` entry | `1.0.8802.1.1.2.1.4.1.1` | 4 chassisIdSubtype, 5 chassisId, 6 portIdSubtype, 7 portId, 8 portDesc, 9 sysName; index timeMark.localPortNum.remIndex |
| `lldpRemManAddrTable` entry | `1.0.8802.1.1.2.1.4.2.1` | column 3; index timeMark.localPortNum.remIndex.addrSubtype.addrLen.addr |
| `lldpLocPortTable` entry | `1.0.8802.1.1.2.1.3.7.1` | 2 portIdSubtype, 3 portId, 4 portDesc |
| `lldpLocChassisId` | `1.0.8802.1.1.2.1.3.2.0` | |
| `cdpCacheTable` entry | `1.3.6.1.4.1.9.9.23.1.2.1.1` | 3 addressType, 4 address, 6 deviceId, 7 devicePort, 8 platform; index ifIndex.deviceIndex |
| MIKROTIK-MIB `mtxrNeighborTable` entry | `1.3.6.1.4.1.14988.1.1.11.1.1` | 2 ipAddress, 3 macAddress, 5 platform, 6 identity, 8 interfaceID (= local ifIndex) |

The MIKROTIK-MIB columns were checked against the MIB file in the LibreNMS source tree.

**RouterOS API.** `/ip/neighbor/print` with proplist `interface,address,mac-address,identity,platform,interface-name,discovered-by`.

**Schedule.**
- `GNC_TOPOLOGY_INTERVAL` defaults to `30m`, minimum `5m`. The first run is 1 minute after start.
- A device is also collected when someone presses "Polling sekarang".

**Missing neighbours.**
- A row not seen in the device's last successful collection is "Hilang sejak {waktu}".
- After 7 days it is deleted.

**Matching order, first unique hit wins:**
1. management IP;
2. chassis MAC (`devices.lldp_chassis_id`, or any port MAC of the device);
3. normalised sysName.

Cross-tenant matches are allowed, then filtered by the caller's scope when shown.

**Port matching order:** ifName, then ifDescr, then ifAlias, then port MAC.

**Edges.**
- Both directions of the same cable merge into one edge.
- A parent edge between the same two devices is replaced by the physical edge.

**Tetangga tab.**
- Columns: local port, neighbour, remote port, protocol, IP (mono), platform, last seen.
- The neighbour cell links to the device when it is monitored. Otherwise it reads "Belum dipantau" with a "Pantau" button, which links to `/devices/new?ip=&hostname=&tenant=&parent=`.

**Cross-customer neighbours** (spec §13). When the remote device is outside the caller's scope, the row shows only what the caller's own device reported (name, port, IP), with no status and no "Pantau".

**Map rendering.**
- Utilisation bins are `<50` green, `50–80` amber, `≥80` red. This is already in `edgeStyle` from 2a.
- A down port or a missing neighbour is drawn as a dashed grey line.
- Unmonitored neighbours are hidden by default. The option "Tampilkan tetangga yang belum dipantau" shows them as hollow nodes.

## Decisions this plan makes

- **Ambiguous keys.** A key that maps to more than one device (several devices behind one NAT IP, duplicate sysNames, a shared VRRP MAC) is skipped, and matching moves to the next method. A neighbour with no unique match stays unmatched.
- **sysName normalisation.** Lowercase, trim, cut at the first `.`. It compares against both `devices.sys_name` and `devices.hostname`.
- **Local port resolution for LLDP.**
  1. `lldpLocPortId`, when its subtype is interfaceName (5) or local (7), compared with ifName then ifDescr.
  2. Then `lldpLocPortDesc` compared with ifDescr then ifAlias.
  3. Then `localPortNum` as ifIndex.
  4. If nothing matches, `local_port_name` keeps the raw port id and `local_port_id` is NULL.
- **Chassis and port id formatting.** Subtype macAddress (4 for chassis, 3 for port) becomes lowercase `aa:bb:cc:dd:ee:ff`. networkAddress is decoded to an IP. Everything else is sanitised text (`snmpx.Sanitize`).
- **Collection per device.**
  - LLDP is always tried.
  - CDP when `vendor = 'cisco'`.
  - For MikroTik (`vendor = 'mikrotik'`): the RouterOS API when `api_credential_id` is set, else `mtxrNeighborTable`.
  - Each table is walked with `WalkLimit(…, 5000)`. More than 512 neighbours on one device are truncated, with a warning log.
  - An SNMP error on one table does not drop the others.
  - A device whose walk fails keeps its existing rows. They age out only by the 7-day rule.
- **Writes.**
  - Each successful collection upserts the device's rows with `last_seen` set to the run time, and sets `devices.neighbors_at` to the same time.
  - Rows of that device not seen in this run are left alone. A row is **missing** when `last_seen < devices.neighbors_at`.
- **Unmonitored neighbours on the map.**
  - The topology includes them as nodes with `unmonitored: true`, keyed `u:<chassis id, else mgmt IP, else normalised sysName>`, so two devices that see the same unmonitored box share one node.
  - Only neighbours reported by in-scope devices are included.
  - The map hides them unless the option is on.
- **Cross-customer masking.** When the matched remote device belongs to a tenant outside the caller's scope:
  - `GET /devices/{id}/neighbors` returns `remote_device_id: null` and `remote_outside_scope: true`. `remote_name`, `remote_port` and `remote_mgmt_ip` are exactly what the reporting device sent; nothing comes from GNC's own records (hostname, chassis, status, platform) and there is no `monitor_url`.
  - Reverse rows (reported by another device about this one) are included only when the reporting device is in scope.
  - The map edge goes to the `ext:gnc` node.
- **Edge utilisation.** The maximum of `max(in_bps, out_bps) / speed_bps × 100` over both ends whose speed is known. Ends outside the caller's scope are not used. `Util` is nil when no end qualifies.
- **Edge status.**
  - `down` when either matched port has `oper_status <> 1`;
  - else `stale` when every row behind the edge is missing (rule above);
  - else `up`.
- **Edge identity.** `n:<min deviceId>:<max deviceId>:<portKeyA>|<portKeyB>`, with the port keys sorted, so both directions collapse into one edge.
- **Refresh.** There is no separate endpoint. "Polling sekarang" (the existing `Server.PollNow`) also collects that device's neighbours in the background, as the spec says.

## Review Focus

1. **Two switches with the same hostname** in different customers (for example "core-sw") must not get linked to each other through sysName matching. An ambiguous name is skipped. Test: Task 2.
2. **A neighbour whose remote port is reported by MAC** (common on cheap switches and APs) must still match the right port, or the edge stays without a port label. It must not be attached to a random port. Test: Task 2.
3. **The same cable reported by both ends**, or by LLDP and CDP at once, must appear as one edge on the map, not two or four. Test: Task 4.
4. **A customer's device seeing a GNC core switch.**
   - The Tetangga tab shows only what the customer's device itself reported, with no status, no link and no "Pantau".
   - The map shows "Jaringan GNC".
   - Data from GNC's own records (stored hostname, chassis, platform, status) never reaches the customer.

   Tests: Task 4, Task 5.
5. **A device that stops answering SNMP** keeps showing its last known neighbours unchanged. A failed walk never wipes the table, and never marks rows missing. Rows only age out by the 7-day purge. Test: Task 3.

---

### Task 1: Neighbour table parsers

**Files:**
- Create: `internal/neighbors/neighbor.go`, `lldp.go`, `cdp.go`, `mikrotik.go`
- Test: `internal/neighbors/parse_test.go`

**Interfaces:**
- Produces:

  ```go
  type Neighbor struct {
      Protocol string          // "lldp" | "cdp" | "mndp"
      LocalIfIndex int         // 0 when unknown
      LocalPortName string
      RemoteChassisID, RemoteSysName, RemotePort, RemotePortDescr, RemoteMgmtIP, RemotePlatform string
  }
  type LocalPort struct{ IfIndex int; Name, Descr, Alias, MAC string } // from store.Port
  func ParseLLDP(rem, manAddr, locPorts []snmpx.PDU, ports []LocalPort) []Neighbor
  func ParseCDP(cache []snmpx.PDU, ports []LocalPort) []Neighbor
  func ParseMikroTikSNMP(table []snmpx.PDU, ports []LocalPort) []Neighbor
  func ParseRouterOS(rows []map[string]string, ports []LocalPort) []Neighbor
  func FormatMAC(b []byte) string   // "aa:bb:cc:dd:ee:ff", "" unless len 6
  ```

- [ ] **Step 1: Write the failing tests**, using hand-built PDUs.
  - **LLDP basics.** `TestParseLLDP`: two remote entries on localPortNum 12 and 13; chassis subtype 4 with 6 bytes → MAC string; port subtype 5 "Gi1/0/1"; sysName "cisco-core-01".
  - **Management address.** The manAddr index `…3.0.12.1.1.4.10.0.0.2` → `RemoteMgmtIP` "10.0.0.2". The variant without the length byte (`…3.0.12.1.1.10.0.0.2`) parses too.
  - **Local port resolution.**
    - `TestLLDPLocalPortByName`: `lldpLocPortId` "ether2" with subtype 5 resolves to the port named ether2 even though `localPortNum` is 7.
    - `TestLLDPLocalPortFallsBackToIfIndex`.
  - **CDP.** `TestParseCDP`:
    - index `.10101.3` → `LocalIfIndex` 10101;
    - address type 1 with 4 bytes → IP;
    - deviceId "SW-RUIJIE.gnc.local" kept raw;
    - devicePort "GigabitEthernet 0/1".
  - **MikroTik SNMP.** `TestParseMikroTikSNMP`: interfaceID 3 → `LocalIfIndex` 3; MAC bytes formatted; identity → sysName; protocol `mndp`.
  - **RouterOS API.** `TestParseRouterOS`: `discovered-by` "cdp,lldp" → protocol `lldp`; "mndp" → `mndp`; `interface-name` → `RemotePort`; `interface` "ether1" resolves the local port.
  - **Bad input.** `TestParseGarbage`: missing columns and short indexes are skipped without panicking.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/neighbors`

  Expected: FAIL (package missing).

- [ ] **Step 3: Implement** per the Interfaces and Decisions.
- [ ] **Step 4: Run the tests to verify they pass**

  Run: `go test -count=1 ./internal/neighbors`. Expected: PASS.

- [ ] **Step 5: Commit** with message `neighbors: parse LLDP, CDP and MikroTik neighbour tables`.

### Task 2: Matcher

**Files:**
- Create: `internal/neighbors/match.go`
- Test: `internal/neighbors/match_test.go`

**Interfaces:**
- Consumes: `Neighbor` (Task 1); `store.Device` and `store.Port`.
- Produces:
  - `type Index struct{…}` and `NewIndex(devices []store.Device, ports []store.Port) *Index`.
  - `(*Index).Match(n Neighbor, selfID int64) (deviceID int64, portID int64, ok bool)`:
    - `portID` is 0 when the remote port is unknown;
    - it never returns `selfID`.
  - `NormalizeName(s string) string`.

- [ ] **Step 1: Write the failing tests**
  - `TestMatchByIP`: a unique IP → that device.
  - `TestAmbiguousIPFallsThrough`: two devices share an IP and the chassis MAC matches a port MAC of one of them → that one.
  - `TestAmbiguousNameSkipped`: "core-sw" in tenants A and B, with no IP and no MAC → no match.
  - `TestNameNormalised`: "SW-RUIJIE.gnc.local" matches sysName "sw-ruijie".
  - `TestPortByMAC`: remote port "00:1a:2b:3c:00:02" matches the port with that MAC on the matched device only. The same MAC on another device is not used.
  - `TestPortOrder`: the remote port equals one port's alias and another port's descr → the descr match wins (name → descr → alias → MAC).
  - `TestNeverSelf`.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/neighbors -run Match`. Expected: FAIL.

- [ ] **Step 3: Implement** with maps keyed by IP, MAC and normalised name, each holding a device-id list. A list longer than 1 is ambiguous.
- [ ] **Step 4: Run the tests to verify they pass**

  Run: `go test -count=1 ./internal/neighbors`. Expected: PASS.

- [ ] **Step 5: Commit** with message `neighbors: match neighbours to devices and ports`.

### Task 3: Storage and collector job

**Files:**
- Create: `internal/db/migrations/0012_neighbors.sql`
- Create: `internal/store/neighbors.go` (register `Neighbors`), `internal/store/neighbors_test.go`
- Modify: `internal/store/devices.go` (`LLDPChassisID string json:"lldp_chassis_id"`, `SetLLDPChassis(ctx, id, chassis string) error`)
- Create: `internal/neighbors/collector.go`, `internal/neighbors/collector_test.go`
- Modify: `internal/routeros/client.go` (`(*Conn).Neighbors(ctx) ([]map[string]string, error)`), `internal/routeros/routerostest/server.go` and `demo.go` (serve `/ip/neighbor/print` from `Options.Neighbors`)
- Modify: `internal/clients/collector.go` (add `Neighbors` to the `Router` interface)
- Modify: `internal/config/config.go` (`TopologyInterval`, with validation), `cmd/gncnms/main.go`

**Interfaces:**
- Consumes: Tasks 1–2; `snmpx.Dial`; `clients.DialRouterOS`; `store.Credentials`; `store.APICredentials`.
- Produces:

  ```sql
  ALTER TABLE devices ADD COLUMN lldp_chassis_id TEXT NOT NULL DEFAULT '';
  ALTER TABLE devices ADD COLUMN neighbors_at TIMESTAMPTZ;
  CREATE TABLE neighbors (
    id BIGSERIAL PRIMARY KEY,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    protocol TEXT NOT NULL CHECK (protocol IN ('lldp','cdp','mndp')),
    local_port_id BIGINT REFERENCES ports(id) ON DELETE SET NULL,
    local_port_name TEXT NOT NULL DEFAULT '',
    remote_chassis_id TEXT NOT NULL DEFAULT '', remote_sys_name TEXT NOT NULL DEFAULT '',
    remote_port TEXT NOT NULL DEFAULT '', remote_port_descr TEXT NOT NULL DEFAULT '',
    remote_mgmt_ip TEXT NOT NULL DEFAULT '', remote_platform TEXT NOT NULL DEFAULT '',
    remote_device_id BIGINT REFERENCES devices(id) ON DELETE SET NULL,
    remote_port_id BIGINT REFERENCES ports(id) ON DELETE SET NULL,
    first_seen TIMESTAMPTZ NOT NULL DEFAULT now(), last_seen TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (device_id, protocol, local_port_name, remote_chassis_id, remote_port));
  CREATE INDEX neighbors_remote ON neighbors(remote_device_id);
  ```

  - `type store.Neighbor` mirrors the columns, plus `LocalPortName`/`RemoteDeviceName`/`RemoteTenantID` joined for reads.
  - `(*store.Neighbors).Save(ctx, deviceID, tenantID int64, rows []NeighborRow, at time.Time) error`:
    - an upsert on the unique key that updates every field and sets `last_seen = at`;
    - sets `devices.neighbors_at = at` in the same transaction;
    - reads return `Missing bool` = `last_seen < devices.neighbors_at`.
  - `(*store.Neighbors).ForDevice(ctx, sc Scope, deviceID int64) ([]Neighbor, error)`: the device's own rows, plus rows of other devices whose `remote_device_id` is this device (shown as the reverse view).
  - `(*store.Neighbors).ForScope(ctx, sc Scope) ([]Neighbor, error)`: rows where the device or the remote device is in scope.
  - `(*store.Neighbors).Purge(ctx, before time.Time) (int64, error)`.
  - `neighbors.NewCollector(Deps{Store, DialSNMP snmpx dial func, DialRouter clients.DialFunc, Log}, interval time.Duration, workers int) *Collector`, with `Run(ctx)`, `CollectDevice(ctx, deviceID int64) error` and `RunOnce(ctx)`.
    - `RunOnce` rebuilds the `Index` once per run (unscoped `AllActive` plus all ports).
    - It runs `Purge(now − 7d)` once per run.
    - It uses 4 workers.
  - In `main.go`, the `PollNow` hook also starts `go neighborCollector.CollectDevice(context.Background(), id)` after the poll.

- [ ] **Step 1: Write the failing tests**
  - **Store.** `TestNeighborsSaveUpsert`: saving the same key twice keeps one row with the newer `last_seen` and a changed `remote_sys_name`.
  - **Store.** `TestNeighborsMissing`: save rows A and B at t1, then only A at t2 → B reads `Missing: true` and A `Missing: false`.
  - **Store.** `TestNeighborsForDeviceIncludesReverse`.
  - **Store.** `TestNeighborsPurge`.
  - **Collector.** `TestCollectorKeepsRowsOnWalkError`: the fake SNMP client errors → the existing rows stay, and `last_seen` and `devices.neighbors_at` are unchanged, so nothing turns missing.
  - **Collector.** `TestCollectorPartialTables`: CDP errors and LLDP succeeds → the LLDP rows are saved.
  - **Collector.** `TestCollectorRouterOSPreferred`: a MikroTik device with `api_credential_id` → the fake router's `/ip/neighbor/print` is called (`Commands()` contains it) and the SNMP `mtxrNeighborTable` is not walked.
  - **Collector.** `TestCollectorStoresLocalChassis`: `lldpLocChassisId` of 6 bytes → `devices.lldp_chassis_id` formatted as a MAC.
  - **Collector.** `TestCollectorTruncates512`.
  - **Config.** `GNC_TOPOLOGY_INTERVAL=4m` → error; the default is 30 m.

- [ ] **Step 2: Run them to verify they fail**

  Run: `bash scripts/dev-db.sh && go test -count=1 ./internal/store ./internal/neighbors ./internal/routeros/... ./internal/config -run 'Neighbors|Collector|Topology'`

  Expected: FAIL.

- [ ] **Step 3: Implement.**
  - Look up credentials the way the poller does.
  - In `main.go`: `go neighborCollector.Run(ctx)` after the scheduler starts, with the first run after 1 minute.

- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `neighbors: store, collector job and RouterOS neighbour list`.

### Task 4: Physical edges in the topology

**Files:**
- Modify: `internal/topology/topology.go`, `internal/topology/topology_test.go`
- Modify: `internal/api/topology.go` (load neighbours and ports, call the merge)

**Interfaces:**
- Consumes:
  - 2a's `Graph`, `Edge` and `Build`;
  - `store.Neighbors.ForScope` (Task 3);
  - `store.Ports` (current `in_bps`/`out_bps`/`speed_bps`/`oper_status`).
- Produces:
  - `func AddNeighbors(g *Graph, ns []store.Neighbor, ports map[int64]store.Port, sc store.Scope)`.
  - `Edge` gains `Parent bool` (`json:"parent"`): true when the physical edge replaces a parent edge between the same pair.
  - `Edge.Kind` is the protocol of the newest row. LLDP wins over CDP, and CDP over MNDP, when `last_seen` is equal.
  - `Node` gains `Unmonitored bool` (`json:"unmonitored"`). Unmonitored nodes carry `Name` (reported sysName), `IP` (reported management IP) and `Site` of the reporting device, and no status.

- [ ] **Step 1: Write the failing tests**
  - **Merging.** `TestNeighborEdgesMergeBothDirections`: A→B (Gi1/0/1 ↔ ether1) seen by LLDP from both sides, plus CDP from A → one edge, kind `lldp`, `FromPort`/`ToPort` set.
  - **Parent replacement.** `TestNeighborReplacesParentEdge`: a parent edge A–B plus a neighbour edge A–B → one edge with `Parent: true`.
  - **Utilisation.** `TestEdgeUtilFromPorts`: the local port at 1 Gbps with `out_bps` 850 Mbps → `Util` 85.
  - **Speed 0.** `TestEdgeUtilNilWhenNoSpeed`.
  - **Status.** `TestEdgeStatus`: either port down → `down`; every row behind the edge `Missing` → `stale`; one of two rows missing → `up`.
  - **Out-of-scope remote.** `TestNeighborOutOfScopeGoesToExternal`: the remote device in tenant B, scope {A} → the edge's `To` is `ext:gnc`, and the marshalled JSON contains neither B's hostname nor B's port names.
  - **Unmonitored.** `TestUnmonitoredNeighborsShareNode`: two devices report the same unmatched chassis → one node `u:<chassis>` with `Unmonitored: true` and two edges.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/topology`. Expected: FAIL.

- [ ] **Step 3: Implement.** The handler passes `ports` keyed by id for the ports referenced by the neighbour rows, loaded with one query.

- [ ] **Step 4: Run the tests to verify they pass**

  Run: `go test -count=1 ./internal/topology ./internal/api`. Expected: PASS.

- [ ] **Step 5: Commit** with message `topology: physical links from neighbours with status and utilisation`.

### Task 5: Neighbours API

**Files:**
- Create: `internal/api/neighbors.go`, `internal/api/neighbors_test.go`
- Modify: `internal/api/server.go`

**Interfaces:**
- Produces:
  - `GET /api/v1/devices/{id}/neighbors` returns `[{id, protocol, local_port, local_port_id, remote_name, remote_device_id, remote_outside_scope, remote_status, remote_port, remote_mgmt_ip, remote_platform, remote_chassis_id, last_seen, missing, direction: "out" | "in", monitor_url}]`.
    - `remote_name`: the matched device's hostname when in scope; else the reported sysName; else the chassis id.
    - `remote_status`: the matched device's status, only when in scope.
    - `monitor_url` is set only when unmatched and the caller can write devices:
      `/devices/new?ip=<mgmt ip>&hostname=<sysName normalised>&tenant=<this device's tenant>&parent=<this device id>`, with each value URL-encoded and empty values omitted.

- [ ] **Step 1: Write the failing tests**
  - **Masking.** `TestNeighborsMaskOutOfScope`: a demo-tenant device reports sysName "core-gnc" and IP 10.0.0.1, matched to a device of another tenant stored with hostname "cisco-core-01".
    - A viewer of the demo tenant gets `remote_name` "core-gnc", `remote_mgmt_ip` "10.0.0.1", `remote_device_id` null, `remote_outside_scope` true, empty `remote_status`, `remote_platform` and `remote_chassis_id`, and no `monitor_url`.
    - The body contains no "cisco-core-01".
    - Staff get the hostname and status.
  - **Reverse rows.** `TestNeighborsReverseNeedsReporterInScope`: a row reported by the other tenant's device about the demo device is absent for the demo viewer and present for staff.
  - **Pantau link.** `TestNeighborsMonitorURL`: unmatched with IP 10.20.0.50 and sysName "AP-Gudang-02.lan" → `monitor_url` `/devices/new?ip=10.20.0.50&hostname=ap-gudang-02&tenant=1&parent=7`. A viewer gets no `monitor_url`.
  - **Scope.** `TestNeighborsScope404`: another tenant's device → 404.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -count=1 ./internal/api -run Neighbors`. Expected: FAIL.

- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the tests to verify they pass**

  Run the Step 2 command and `go test -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** with message `api: device neighbours with scope masking`.

### Task 6: Web: Tetangga tab, device panel, map links

**Files:**
- Create: `web/src/components/NeighborsTab.tsx`, `web/src/components/neighborsData.ts`, `neighborsData.test.mjs`
- Modify:
  - `web/src/pages/DeviceDetail.tsx`: the Tetangga tab, plus the "Tetangga terhubung" panel on the Ringkasan tab;
  - `web/src/components/PortFaceplate.tsx`: the neighbour line in the tooltip;
  - `web/src/components/map/NetworkMap.tsx` and `MapSidePanel.tsx`: edge labels and the edge side panel;
  - `web/src/api.ts`;
  - i18n files.

**Interfaces:**
- Consumes: Task 5 endpoints; topology edges with `kind`, `from_port`, `to_port`, `util`, `status` and `parent`.
- Produces:
  - `sortNeighbors(rows)`: matched before unmatched, then by local port in natural order (`ether2` < `ether10`, `Gi1/0/2` < `Gi1/0/10`).
  - `neighborSummary(rows): {total, unmatched}`.
  - `edgeLabel(e: Edge, zoom: number): string | null`: `"Gi1/0/1 ↔ ether1"` at zoom ≥ 1; `null` below, where the label shows only on hover.
  - `visibleGraph(t: Topology, showUnmonitored: boolean): Topology`: drops `unmonitored` nodes and their edges unless the option is on.
  - `portNeighbor(rows, ifIndex): string | null`: the neighbour text for the faceplate tooltip.

- [ ] **Step 1: Write the failing tests**
  - natural sort order;
  - summary counts;
  - `edgeLabel` at zoom 0.8 → null, at 1.2 → the label; a parent-only edge → null.
  - `visibleGraph` with the option off removes the unmonitored node and its edge; with it on, both stay.
- [ ] **Step 2: Run them to verify they fail** with `cd web && npm test`. Expected: FAIL.
- [ ] **Step 3: Implement**
  - **Tetangga tab.**
    - Table: local port (mono), neighbour, remote port (mono), protocol badge, IP (mono), platform, last seen.
    - The neighbour cell:
      - matched and in scope: a link to the device with its status;
      - masked: the reported name in plain text, no status;
      - unmatched: "Belum dipantau" plus the "Pantau" button when `monitor_url` is set.
    - Missing rows have muted text and the note "Hilang sejak {waktu}".
    - Empty state: "Belum ada tetangga. Aktifkan LLDP atau CDP di perangkat ini, lalu klik Polling sekarang."
  - **Ringkasan panel** "Tetangga terhubung": up to 5 neighbours and a "Semua tetangga" link. Hidden when there are none.
  - **Faceplate tooltip.** Adds the neighbour line ("Tetangga: sw-ruijie, Gi0/1") via `portNeighbor`.
  - **Map.**
    - Physical edges are thicker than parent edges.
    - Port labels per `edgeLabel`.
    - The edge side panel shows ports, speed, in/out, utilisation and protocol.
    - The Utilisasi mode appears automatically because edges now carry `util` (2a hides it otherwise).
    - Option "Tampilkan tetangga yang belum dipantau" (off by default, kept in `localStorage["gnc.map.unmonitored"]`). Unmonitored nodes are drawn hollow with a dashed outline; their side panel shows name, IP and a "Pantau" link for users who can write devices.
- [ ] **Step 4: Verify** with `cd web && npm test && npm run typecheck && npm run build`. Expected: pass.
- [ ] **Step 5: Commit** with message `web: neighbours tab, device panel and physical links on the map`.

### Task 7: Simulator data, integration test, smoke and docs

**Files:**
- Modify: `scripts/gen-snmprec.py` and the regenerated `testdata/snmprec/*.snmprec`
- Modify: `internal/routeros/routerostest/demo.go` (demo neighbours)
- Create: `internal/neighbors/snmpsim_integration_test.go` (`//go:build integration`)
- Modify: `scripts/ui-smoke.mjs`, `README.md`

- [ ] **Step 1: Update `gen-snmprec.py`.**
  - Per-vendor MAC base, so port MACs differ between simulators. This fixes the shared `0x1A2B3C00` base.
  - `lldpLocChassisId` per vendor.
  - `lldpLocPortTable` rows for each port.
  - Remote entries forming the demo cabling:
    - cisco Te1/1/1 ↔ mikrotik sfp-sfpplus1;
    - cisco Gi1/0/1 ↔ ruijie Gi0/1;
    - cisco Gi1/0/2 ↔ fortigate port1;
    - fortigate port2 ↔ aruba bond0 (aruba reports its port by MAC);
    - mikrotik ether2 → "ap-gudang-02", IP 10.20.0.50, unmonitored.
  - Each side reports the other, with `lldpRemManAddrTable` pointing to the simulator IPs the dev stack assigns.
  - A CDP cache entry on cisco for the ruijie link.
  - `mtxrNeighborTable` rows on mikrotik.

  Then regenerate the files.
- [ ] **Step 2: Write the integration test.** `TestSnmpsimNeighbors` runs `RunOnce` against snmpsim and asserts:
  - the four cables are matched to the right device pairs and ports;
  - "ap-gudang-02" is unmatched;
  - the topology for the demo tenant has exactly 4 physical edges.
- [ ] **Step 3: Run the tests.**

  Run: `make integration` (it includes `-run Snmpsim`)

  Expected: PASS, including `TestSnmpsimNeighbors`.
- [ ] **Step 4: Smoke run.**
  - `ui-smoke.mjs` opens the Tetangga tab of cisco-core-01, asserts 3 matched neighbours, and screenshots `/map` in Utilisasi mode at both sizes.
  - As the CV Contoh Jaya viewer, it asserts that the map contains no text "cisco-core-01".

  Run: `GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start && node scripts/ui-smoke.mjs && make unit && (cd web && npm test && npm run typecheck && npm run build)`

  Expected: all exit 0.
- [ ] **Step 5: Document and commit.**
  - Update `README.md`: the supported neighbour protocols, enabling LLDP on MikroTik (`/ip neighbor discovery-settings set protocol=cdp,lldp,mndp`), `GNC_TOPOLOGY_INTERVAL`, and the "Pantau" flow.
  - Commit with message `dev: simulator neighbours, integration test, smoke and docs for stage 2d`.
