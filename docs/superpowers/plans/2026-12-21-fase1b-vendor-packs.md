# Stage 1b: Vendor Poller Packs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship builtin poller packs for MikroTik, FortiGate, Cisco and standard PoE, each with ready-made alert rules a tenant admin can switch on, built on the 1a custom poller engine.

**Architecture:** Packs are YAML files embedded in the binary (`internal/pollerpack/packs`). They are loaded and validated at startup and synced into the `pollers` table as builtin rows, keyed by `key` and upgraded by `version`. Pack alerts are per-tenant templates: a rule row exists only once a tenant switches one on, linked by `alert_rules.template`. Pollers, rule pickers and templates are listed only where a poller has stored rows, so a device page never fills with empty vendor tables. The engine gains index fields, because some MIB keys (the wireless client MAC) exist only in the row index.

**Tech Stack:** Go 1.26 (gosnmp, pgx/v5, chi/v5, new `gopkg.in/yaml.v3`), PostgreSQL 16, snmpsim for integration tests, React 19 + Vite + TS.

**Spec:** `docs/superpowers/specs/2026-12-20-fase1-poller-universal-design.md`, section 9 (packs), with 6.1 (builtin pollers), 6.2 (definition format) and 8.3 (vendor MIBs not bundled).

## Global Constraints

- Packs are YAML embedded in the binary under `internal/pollerpack/`; each entry is the 6.2 definition plus `key`, `name`, `version`, `scope`, `interval`.
- OIDs in packs are numeric; every OID field keeps its object name in `mib` as `MODULE::object`. Vendor MIB files are not bundled (8.3).
- Builtin pollers cannot be edited, only copied ("Salin dan ubah"); `Pollers.Update` keeps refusing builtins.
- On upgrade, builtins are upserted by `key` when the pack version is newer, without touching GNC copies and without changing `enabled` (6.1).
- `mikrotik.simple_queues` is disabled by default and scoped to tag `queue-monitor` (9).
- Pack alerts start off; a tenant admin only has to switch them on (9).
- Ruijie and Aruba packs are out of scope here; they get their own short design at the end of 1b (9).
- Code and comments in English; UI copy Indonesian-first; `web/src/i18n/id.ts` is canonical and `en.ts` has the same keys.
- DESIGN.md copy rules: no uppercase labels, no middot, arrow or em dash, no emoji; monospace only for identifiers.
- The only new Go dependency is `gopkg.in/yaml.v3`.
- Postgres-backed tests skip without a database: run `bash scripts/dev-db.sh` first and check that no test reports "postgres unavailable".
- Commit by path: `git add -- $F && git commit -q -m "<msg>" -- $F`, ending every message with the session's `Co-Authored-By:` and `Claude-Session:` trailer lines. No model names in commits or files.

## Review Focus

1. A pack key already used by a GNC-made poller: sync skips that entry with a warning, leaves the GNC poller as it was, and the app still starts. (Task 4, `TestSyncSkipsCustomKey`)
2. Upgrade with a builtin that GNC switched off, a GNC copy of it, an unchanged version and a stored version newer than the pack: `enabled` stays off, the copy is untouched, and the last two cases write nothing. (Task 4, `TestSyncUpgradeKeepsEnabled`, `TestSyncSameVersionNoWrite`, `TestSyncNoDowngrade`, `TestSyncLeavesCopies`)
3. A row index that is shorter than the field's range, non-numeric, or has a part over 255 for a MAC or IP: the field is nil and the poll goes on, no panic. (Task 1, `TestIndexValue`)
4. A tenant viewer switching a template, a tenant whose devices the poller does not cover, and a tenant admin naming another tenant: 403, 400 and 403, and no rule is created. (Task 7, `TestRuleTemplateViewerForbidden`, `TestRuleTemplateUnassignedPoller`, `TestRuleTemplateOtherTenant`)
5. YAML enum maps with integer keys (`1: down`) decode to string keys; a misspelt field (`intervall:`) is rejected with the file name, entry key and the bad field in the error. (Task 3, `TestLoadFSIntEnumKeys`, `TestLoadFSRejectsUnknownField`)

---

### Task 1: Index fields in the engine

**Files:**
- Modify: `internal/store/pollers.go` (PollerField)
- Create: `internal/custompoll/index.go`
- Modify: `internal/custompoll/definition.go`, `internal/custompoll/run.go`
- Test: `internal/custompoll/index_test.go`, `internal/custompoll/definition_test.go`, `internal/custompoll/run_test.go`

**Interfaces:**
- Produces: `store.PollerField.Index string` with tag `json:"index,omitempty"`: a 1-based sub-identifier range of the row index, `"7"` or `"1-6"`.
- Produces: `func IndexValue(f store.PollerField, index string) any` in `internal/custompoll/index.go`.

- [ ] **Step 1: Write the failing tests**

`TestIndexValue` (table test) with index `"220.44.110.1.2.3.5"`:
- `{Type:"mac", Index:"1-6"}` → `"dc:2c:6e:01:02:03"`
- `{Type:"gauge", Index:"7"}` → `float64(5)`
- `{Type:"text", Index:"2-3"}` → `"44.110"`
- `{Type:"ip", Index:"4-7"}` → `"1.2.3.5"`
- `{Type:"gauge", Index:"8"}` → `nil` (out of range)
- `{Type:"mac", Index:"3-8"}` → `nil`
- index `"300.1.2.3.4.5"`, `{Type:"mac", Index:"1-6"}` → `nil` (part over 255)
- index `"a.b"`, `{Type:"gauge", Index:"1"}` → `nil`
- index `""`, `{Type:"text", Index:"1"}` → `nil`

`TestValidateIndexFields` (on a valid table poller, change one field each case; assert the error key `fields.<i>.index` or `fields` as named):
- index on a scalar poller → error on `fields.0.index`
- index together with `oid` → error; index together with `formula` → error
- `Index:"0"`, `"6-1"`, `"1-200"`, `"x"` → error (parts must satisfy 1 ≤ a ≤ b ≤ 128)
- `{Type:"mac", Index:"1-5"}` → error (mac needs 6 parts); `{Type:"ip", Index:"1-3"}` → error (ip needs 4); `{Type:"gauge", Index:"1-2"}` → error (gauge needs 1); `{Type:"enum", Index:"1"}` → error
- a table whose only fields are index fields → error on `fields` with "tabel perlu minimal satu kolom OID"
- `{Name:"mac", Type:"mac", Index:"1-6"}` next to an OID field → valid; may be the label

`TestRunTableIndexFields`: fake client walking `.1.3.6.1.4.1.14988.1.1.1.2.1.3` returns one varbind at `….3.220.44.110.1.2.3.5` = -61. Poller fields: `strength` (`.3`, gauge), `mac` (index `1-6`), `iface` (index `7`), `dbm2` (formula `strength*2`). Assert the one row has `mac="dc:2c:6e:01:02:03"`, `iface=5.0`, `dbm2=-122.0`.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/custompoll -run 'TestIndexValue|TestValidateIndexFields|TestRunTableIndexFields' -v`
Expected: FAIL to compile, `IndexValue` and `PollerField.Index` undefined.

- [ ] **Step 3: Implement**

- `store.PollerField.Index` as above.
- `IndexValue`: split the index on `.`, take parts a..b; any part not a non-negative integer, or out of range → nil. `gauge` → float64 of the single part; `text` → parts joined with `.`; `mac` → 6 parts each ≤ 255, formatted with the existing `colonHex`; `ip` → 4 parts each ≤ 255, dotted.
- `validateDefinition`: the rules from Step 1, using the existing per-field error key pattern; the "OID required" rule now exempts fields with a formula or an index. Index fields count as visible fields for `label`, never for `graph` unless gauge.
- `runTable`: after rows are built from the walks and before `applyFormulas`, set `row.Values[f.Name] = IndexValue(f, row.Index)` for every index field. `oidFields` already skips fields without an OID.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/custompoll -v -count=1 2>&1 | tail -5`
Expected: PASS, `ok gncnms/internal/custompoll`.

- [ ] **Step 5: Commit** `feat: pollers can read table fields from the row index`

---

### Task 2: Index fields in the poller form

**Files:**
- Modify: `web/src/components/pollerData.ts`, `web/src/components/PollerForm.tsx`, `web/src/api.ts`
- Modify: `web/src/i18n/id.ts`, `web/src/i18n/en.ts`
- Test: `web/src/components/pollerData.test.mjs`

**Interfaces:**
- Consumes: `index` on poller fields (Task 1).
- Produces: `FieldDraft.index: string`; `PollerField.index?: string` in `api.ts`.

- [ ] **Step 1: Write the failing tests**

- `fromPoller` on a table poller with field `{name:"mac", type:"mac", index:"1-6"}` → draft field `index === "1-6"`, `oid === ""`.
- `toPayload` of that draft → field has `index: "1-6"` and no `oid` key; a field with empty `index` has no `index` key.
- `emptyField().index === ""`.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `cd web && npm test 2>&1 | tail -5`
Expected: FAIL on the three new tests.

- [ ] **Step 3: Implement**

- `FieldDraft.index`, `emptyField`, `fromPoller`, `toPayload` as tested.
- `PollerForm.tsx`: for table pollers, an "Indeks" input beside the OID input in each field row (read-only together with the rest of the form when `readOnly`), with help text from `po.fieldIndexHelp`.
- New i18n keys: `po.fieldIndex` = "Indeks" / "Index"; `po.fieldIndexHelp` = "Ambil nilai dari indeks baris, misalnya 1-6 untuk alamat MAC. Kosongkan OID bila diisi." / "Read the value from the row index, for example 1-6 for a MAC address. Leave the OID empty when set."

- [ ] **Step 4: Run the tests to verify they pass**

Run: `cd web && npm test 2>&1 | tail -3 && npm run typecheck`
Expected: all tests pass, typecheck exits 0.

- [ ] **Step 5: Commit** `feat: poller form edits index fields`

---

### Task 3: Pack loader and pack content

**Files:**
- Create: `internal/pollerpack/pack.go`, `internal/pollerpack/packs/mikrotik.yaml`, `fortigate.yaml`, `cisco.yaml`, `standard.yaml`
- Modify: `go.mod`, `go.sum` (`go get gopkg.in/yaml.v3`)
- Test: `internal/pollerpack/pack_test.go`

**Interfaces:**
- Consumes: `custompoll.Defaults`, `custompoll.Validate` (returns `custompoll.Errors`, empty when valid), `alerting.Validate`, `alerting.KindPollerValue`.
- Produces:

```go
type Entry struct {
	Key        string                 `json:"key"`
	Name       string                 `json:"name"`
	Version    int                    `json:"version"`
	Kind       string                 `json:"kind"`
	Interval   int                    `json:"interval"`
	Enabled    *bool                  `json:"enabled"` // nil means true
	Scope      store.PollerScope      `json:"scope"`
	Definition store.PollerDefinition `json:"definition"`
	Alerts     []Alert                `json:"alerts"`
}
type Alert struct {
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	Field      string  `json:"field"`
	Op         string  `json:"op"`
	Value      string  `json:"value"`
	Threshold  float64 `json:"threshold"`
	Severity   string  `json:"severity"`
	ForSeconds int     `json:"for_seconds"`
}
type Template struct {
	Key        string // "<poller key>.<alert key>"
	Name       string
	Poller     string
	PollerName string
	Severity   string
	Params     store.RuleParams
}
func Load() ([]Entry, error)              // embedded packs
func LoadFS(fsys fs.FS) ([]Entry, error)   // *.yaml at the root of fsys
func (e Entry) Poller() store.Poller       // Builtin true, PackVersion = Version, defaults applied
func Templates(entries []Entry) []Template // entry order, then alert order
```

- [ ] **Step 1: Write the failing tests**

- `TestLoadEmbeddedPacks`: `Load()` returns no error and exactly these 20 keys: `mikrotik.dhcp_leases, mikrotik.hotspot_active, mikrotik.wireless_clients, mikrotik.capsman_clients, mikrotik.optical, mikrotik.poe, mikrotik.lte, mikrotik.ipsec_sa, mikrotik.simple_queues, fortigate.ha_mode, fortigate.ha, fortigate.vpn, fortigate.vdom, fortigate.dhcp, cisco.env_temperature, cisco.env_fan, cisco.env_psu, cisco.stack, standard.poe, standard.poe_ports`. `mikrotik.dhcp_leases` is named "Lease DHCP", `mikrotik.optical` "Optik SFP". `mikrotik.simple_queues` `Poller()` has `Enabled == false` and `Scope.Tags == ["queue-monitor"]`; every other `Poller()` is enabled and `Builtin`. `len(Templates(entries)) == 15` and every template key is unique.
- `TestLoadFSIntEnumKeys` (`fstest.MapFS`, one valid table entry whose enum is `{1: down, 2: up}`): `Definition.Fields[i].Enum["1"] == "down"`.
- `TestLoadFSRejectsUnknownField`: file `x.yaml` with `intervall: 60` on entry `t.a` → error containing `x.yaml`, `t.a` and `intervall`.
- `TestLoadFSRejectsDuplicateKey`: the same key in two files → error naming the key.
- `TestLoadFSRejectsMissingMIB`: an OID field without `mib` → error naming the field.
- `TestLoadFSRejectsBadAlert`: an alert on a hidden field; an alert on a field that is neither graphed nor enum; `==` with a value that is not one of the field's enum labels; severity `fatal` → each an error.
- `TestLoadFSRejectsInvalidDefinition`: version 0, and a definition `custompoll.Validate` rejects → error containing the validator message.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/pollerpack -v`
Expected: FAIL, package has no Go files.

- [ ] **Step 3: Implement `pack.go`**

Decode each file with yaml.v3 into `any`; convert every map key with `fmt.Sprint` (so `1: down` becomes `"1"`); `json.Marshal` the result; decode with `json.Decoder.DisallowUnknownFields` into `[]Entry`. Wrap every error as `<file>: <key or entry index>: <reason>`. Validation per entry: version ≥ 1; keys unique across files; `Poller()` passes `custompoll.Validate`; each OID field's `mib` matches `^[A-Za-z][A-Za-z0-9-]*::[a-z][A-Za-z0-9]*$`; alert keys match `^[a-z0-9_]{1,32}$` and are unique in the entry; an alert field is visible and graphed or enum; for an enum field the op is `==` or `!=` and the value is one of its labels; severity is `info`, `warning` or `critical`; the template's rule passes `alerting.Validate`. Embed with `//go:embed packs/*.yaml`.

- [ ] **Step 4: Write the pack files**

Copy these four files verbatim. OIDs were resolved from the vendor MIBs with gosmi; table field OIDs are relative to the table entry.

`internal/pollerpack/packs/mikrotik.yaml`:

```yaml
- key: mikrotik.dhcp_leases
  name: Lease DHCP
  version: 1
  kind: scalar
  interval: 60
  scope: {vendors: [mikrotik]}
  definition:
    graph: [leases]
    fields:
      - {name: leases, oid: .1.3.6.1.4.1.14988.1.1.6.1.0, type: gauge, mib: MIKROTIK-MIB::mtxrDHCPLeaseCount}

- key: mikrotik.hotspot_active
  name: Pengguna hotspot aktif
  version: 1
  kind: table
  interval: 300
  scope: {vendors: [mikrotik]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.5.1.1
    label: user
    count: true
    max_rows: 5000
    feeds_clients: hotspot
    fields:
      - {name: user, oid: .3, type: text, mib: MIKROTIK-MIB::mtxrHotspotActiveUserName}
      - {name: ip, oid: .5, type: ip, mib: MIKROTIK-MIB::mtxrHotspotActiveUserIP}
      - {name: mac, oid: .6, type: mac, mib: MIKROTIK-MIB::mtxrHotspotActiveUserMAC}
      - {name: connected, oid: .7, type: seconds, mib: MIKROTIK-MIB::mtxrHotspotActiveUserConnectTime}
      - {name: valid_until, oid: .8, type: seconds, mib: MIKROTIK-MIB::mtxrHotspotActiveUserValidTillTime}
      - {name: bytes_in, oid: .12, type: counter, unit: B, mib: MIKROTIK-MIB::mtxrHotspotActiveUserBytesIn}
      - {name: bytes_out, oid: .13, type: counter, unit: B, mib: MIKROTIK-MIB::mtxrHotspotActiveUserBytesOut}

- key: mikrotik.wireless_clients
  name: Klien wireless
  version: 1
  kind: table
  interval: 300
  scope: {vendors: [mikrotik]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.1.2.1
    label: mac
    count: true
    max_rows: 5000
    feeds_clients: wireless
    fields:
      - {name: mac, type: mac, index: "1-6"}
      - {name: iface, type: gauge, index: "7", hidden: true}
      - {name: radio, oid: .20, type: text, mib: MIKROTIK-MIB::mtxrWlRtabRadioName}
      - {name: signal, oid: .3, type: gauge, unit: dBm, mib: MIKROTIK-MIB::mtxrWlRtabStrength}
      - {name: snr, oid: .12, type: gauge, unit: dB, mib: MIKROTIK-MIB::mtxrWlRtabSignalToNoise}
      - {name: tx_rate, oid: .8, type: gauge, unit: bps, mib: MIKROTIK-MIB::mtxrWlRtabTxRate}
      - {name: rx_rate, oid: .9, type: gauge, unit: bps, mib: MIKROTIK-MIB::mtxrWlRtabRxRate}
      - {name: uptime, oid: .11, type: timeticks, mib: MIKROTIK-MIB::mtxrWlRtabUptime}

- key: mikrotik.capsman_clients
  name: Klien CAPsMAN
  version: 1
  kind: table
  interval: 300
  scope: {vendors: [mikrotik]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.1.5.1
    label: mac
    count: true
    max_rows: 5000
    feeds_clients: capsman
    fields:
      - {name: mac, oid: .1, type: mac, mib: MIKROTIK-MIB::mtxrWlCMRtabAddr}
      - {name: ssid, oid: .12, type: text, mib: MIKROTIK-MIB::mtxrWlCMRtabSsid}
      - {name: signal, oid: .11, type: gauge, unit: dBm, mib: MIKROTIK-MIB::mtxrWlCMRtabRxStrength}
      - {name: tx_rate, oid: .8, type: gauge, unit: bps, mib: MIKROTIK-MIB::mtxrWlCMRtabTxRate}
      - {name: rx_rate, oid: .9, type: gauge, unit: bps, mib: MIKROTIK-MIB::mtxrWlCMRtabRxRate}
      - {name: uptime, oid: .3, type: timeticks, mib: MIKROTIK-MIB::mtxrWlCMRtabUptime}

- key: mikrotik.optical
  name: Optik SFP
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [mikrotik]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.19.1.1
    label: name
    graph: [rx_dbm, tx_dbm, temperature]
    fields:
      - {name: name, oid: .2, type: text, mib: MIKROTIK-MIB::mtxrOpticalName}
      - {name: rx_loss, oid: .3, type: enum, enum: {0: tidak, 1: ya}, mib: MIKROTIK-MIB::mtxrOpticalRxLoss}
      - {name: temperature, oid: .6, type: gauge, unit: °C, mib: MIKROTIK-MIB::mtxrOpticalTemperature}
      - {name: tx, oid: .9, type: gauge, hidden: true, mib: MIKROTIK-MIB::mtxrOpticalTxPower}
      - {name: rx, oid: .10, type: gauge, hidden: true, mib: MIKROTIK-MIB::mtxrOpticalRxPower}
      - {name: tx_dbm, type: gauge, formula: tx/1000, unit: dBm}
      - {name: rx_dbm, type: gauge, formula: rx/1000, unit: dBm}
  alerts:
    - {key: rx_loss, name: SFP kehilangan sinyal, field: rx_loss, op: "==", value: ya, severity: critical}
    - {key: weak, name: Sinyal SFP lemah, field: rx_dbm, op: "<", threshold: -25, severity: warning}

- key: mikrotik.poe
  name: PoE MikroTik
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [mikrotik]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.15.1.1
    label: name
    graph: [power]
    fields:
      - {name: name, oid: .2, type: text, mib: MIKROTIK-MIB::mtxrPOEName}
      - name: status
        oid: .3
        type: enum
        mib: MIKROTIK-MIB::mtxrPOEStatus
        enum: {1: mati, 2: menunggu beban, 3: menyala, 4: gangguan, 5: gangguan, 6: gangguan, 7: gangguan,
               8: reset daya, 9: gangguan, 10: gangguan, 11: pembaruan, 12: PoE-in terdeteksi, 13: gangguan,
               14: inisialisasi, 15: gangguan}
      - {name: voltage_raw, oid: .4, type: gauge, hidden: true, mib: MIKROTIK-MIB::mtxrPOEVoltage}
      - {name: current, oid: .5, type: gauge, unit: mA, mib: MIKROTIK-MIB::mtxrPOECurrent}
      - {name: power_raw, oid: .6, type: gauge, hidden: true, mib: MIKROTIK-MIB::mtxrPOEPower}
      - {name: voltage, type: gauge, formula: voltage_raw/10, unit: V}
      - {name: power, type: gauge, formula: power_raw/10, unit: W}
  alerts:
    - {key: fault, name: Port PoE bermasalah, field: status, op: "==", value: gangguan, severity: warning}

- key: mikrotik.lte
  name: Sinyal LTE
  version: 1
  kind: table
  interval: 300
  scope: {vendors: [mikrotik]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.16.1.1
    graph: [rsrp, rsrq, sinr, rssi]
    fields:
      - {name: rssi, oid: .2, type: gauge, unit: dBm, mib: MIKROTIK-MIB::mtxrLTEModemSignalRSSI}
      - {name: rsrq, oid: .3, type: gauge, unit: dB, mib: MIKROTIK-MIB::mtxrLTEModemSignalRSRQ}
      - {name: rsrp, oid: .4, type: gauge, unit: dBm, mib: MIKROTIK-MIB::mtxrLTEModemSignalRSRP}
      - {name: sinr, oid: .7, type: gauge, unit: dB, mib: MIKROTIK-MIB::mtxrLTEModemSignalSINR}
      - name: tech
        oid: .6
        type: enum
        mib: MIKROTIK-MIB::mtxrLTEModemAccessTechnology
        enum: {-1: tidak diketahui, 0: GSM compact, 1: GSM, 2: UMTS, 3: EDGE, 4: HSDPA, 5: HSUPA, 6: HSPA,
               7: LTE, 11: 5G SA, 13: 5G NSA}
  alerts:
    - {key: weak, name: Sinyal LTE lemah, field: rsrp, op: "<", threshold: -110, severity: warning, for_seconds: 600}

- key: mikrotik.ipsec_sa
  name: IPsec SA
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [mikrotik]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.20.2.1
    label: peer
    count: true
    fields:
      - {name: peer, oid: .16, type: ip, mib: MIKROTIK-MIB::mtxrIkeSAPeerAddress}
      - {name: identity, oid: .10, type: text, mib: MIKROTIK-MIB::mtxrIkeSAIdentity}
      - {name: state, oid: .7, type: enum, enum: {1: negosiasi, 2: established, 3: kedaluwarsa, 4: EAP}, mib: MIKROTIK-MIB::mtxrIkeSAState}
      - {name: uptime, oid: .8, type: timeticks, mib: MIKROTIK-MIB::mtxrIkeSAUptime}
      - {name: ph2, oid: .11, type: gauge, mib: MIKROTIK-MIB::mtxrIkeSAPh2Count}
  alerts:
    - {key: down, name: IPsec SA tidak established, field: state, op: "!=", value: established, severity: warning, for_seconds: 300}

- key: mikrotik.simple_queues
  name: Simple queue
  version: 1
  kind: table
  interval: 300
  enabled: false
  scope: {vendors: [mikrotik], tags: [queue-monitor]}
  definition:
    table: .1.3.6.1.4.1.14988.1.1.2.1.1
    label: name
    graph: [bytes_in, bytes_out]
    fields:
      - {name: name, oid: .2, type: text, mib: MIKROTIK-MIB::mtxrQueueSimpleName}
      - {name: bytes_in, oid: .8, type: counter, unit: B, mib: MIKROTIK-MIB::mtxrQueueSimpleBytesIn}
      - {name: bytes_out, oid: .9, type: counter, unit: B, mib: MIKROTIK-MIB::mtxrQueueSimpleBytesOut}
      - {name: dropped_in, oid: .14, type: counter, mib: MIKROTIK-MIB::mtxrQueueSimpleDroppedIn}
      - {name: dropped_out, oid: .15, type: counter, mib: MIKROTIK-MIB::mtxrQueueSimpleDroppedOut}
```

`internal/pollerpack/packs/fortigate.yaml`:

```yaml
- key: fortigate.ha_mode
  name: Mode HA FortiGate
  version: 1
  kind: scalar
  interval: 60
  scope: {vendors: [fortinet]}
  definition:
    fields:
      - {name: mode, oid: .1.3.6.1.4.1.12356.101.13.1.1.0, type: enum, enum: {1: standalone, 2: active-active, 3: active-passive}, mib: FORTINET-FORTIGATE-MIB::fgHaSystemMode}

- key: fortigate.ha
  name: Anggota HA FortiGate
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [fortinet]}
  definition:
    table: .1.3.6.1.4.1.12356.101.13.2.1.1
    label: hostname
    graph: [cpu, memory, sessions]
    fields:
      - {name: hostname, oid: .11, type: text, mib: FORTINET-FORTIGATE-MIB::fgHaStatsHostname}
      - {name: serial, oid: .2, type: text, mib: FORTINET-FORTIGATE-MIB::fgHaStatsSerial}
      - {name: cpu, oid: .3, type: gauge, unit: "%", mib: FORTINET-FORTIGATE-MIB::fgHaStatsCpuUsage}
      - {name: memory, oid: .4, type: gauge, unit: "%", mib: FORTINET-FORTIGATE-MIB::fgHaStatsMemUsage}
      - {name: sessions, oid: .6, type: gauge, mib: FORTINET-FORTIGATE-MIB::fgHaStatsSesCount}
      - {name: sync, oid: .12, type: enum, enum: {0: tidak sinkron, 1: sinkron}, mib: FORTINET-FORTIGATE-MIB::fgHaStatsSyncStatus}
  alerts:
    - {key: unsync, name: HA tidak sinkron, field: sync, op: "==", value: tidak sinkron, severity: critical, for_seconds: 300}

- key: fortigate.vpn
  name: Tunnel VPN FortiGate
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [fortinet]}
  definition:
    table: .1.3.6.1.4.1.12356.101.12.2.2.1
    label: phase2
    graph: [bytes_in, bytes_out]
    fields:
      - {name: phase1, oid: .2, type: text, mib: FORTINET-FORTIGATE-MIB::fgVpnTunEntPhase1Name}
      - {name: phase2, oid: .3, type: text, mib: FORTINET-FORTIGATE-MIB::fgVpnTunEntPhase2Name}
      - {name: remote_gw, oid: .4, type: ip, mib: FORTINET-FORTIGATE-MIB::fgVpnTunEntRemGwyIp}
      - {name: bytes_in, oid: .18, type: counter, unit: B, mib: FORTINET-FORTIGATE-MIB::fgVpnTunEntInOctets}
      - {name: bytes_out, oid: .19, type: counter, unit: B, mib: FORTINET-FORTIGATE-MIB::fgVpnTunEntOutOctets}
      - {name: status, oid: .20, type: enum, enum: {1: down, 2: up}, mib: FORTINET-FORTIGATE-MIB::fgVpnTunEntStatus}
  alerts:
    - {key: down, name: Tunnel VPN down, field: status, op: "==", value: down, severity: critical, for_seconds: 120}

- key: fortigate.vdom
  name: VDOM FortiGate
  version: 1
  kind: table
  interval: 300
  scope: {vendors: [fortinet]}
  definition:
    table: .1.3.6.1.4.1.12356.101.3.2.1.1
    label: name
    graph: [cpu, memory, sessions]
    fields:
      - {name: name, oid: .2, type: text, mib: FORTINET-FORTIGATE-MIB::fgVdEntName}
      - {name: ha_state, oid: .4, type: enum, enum: {1: primary, 2: secondary, 3: standalone}, mib: FORTINET-FORTIGATE-MIB::fgVdEntHaState}
      - {name: cpu, oid: .5, type: gauge, unit: "%", mib: FORTINET-FORTIGATE-MIB::fgVdEntCpuUsage}
      - {name: memory, oid: .6, type: gauge, unit: "%", mib: FORTINET-FORTIGATE-MIB::fgVdEntMemUsage}
      - {name: sessions, oid: .7, type: gauge, mib: FORTINET-FORTIGATE-MIB::fgVdEntSesCount}

- key: fortigate.dhcp
  name: DHCP FortiGate
  version: 1
  kind: table
  interval: 300
  scope: {vendors: [fortinet]}
  definition:
    table: .1.3.6.1.4.1.12356.101.23.2.1.1
    graph: [usage]
    fields:
      - {name: vdom, type: gauge, index: "1"}
      - {name: server, type: gauge, index: "2"}
      - {name: usage, oid: .2, type: gauge, unit: "%", mib: FORTINET-FORTIGATE-MIB::fgDhcpLeaseUsage}
  alerts:
    - {key: full, name: Pool DHCP hampir penuh, field: usage, op: ">=", threshold: 90, severity: warning, for_seconds: 600}
```

`internal/pollerpack/packs/cisco.yaml`:

```yaml
- key: cisco.env_temperature
  name: Suhu Cisco
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [cisco]}
  definition:
    table: .1.3.6.1.4.1.9.9.13.1.3.1
    label: descr
    graph: [value]
    fields:
      - {name: descr, oid: .2, type: text, mib: CISCO-ENVMON-MIB::ciscoEnvMonTemperatureStatusDescr}
      - {name: value, oid: .3, type: gauge, unit: °C, mib: CISCO-ENVMON-MIB::ciscoEnvMonTemperatureStatusValue}
      - {name: threshold, oid: .4, type: gauge, unit: °C, mib: CISCO-ENVMON-MIB::ciscoEnvMonTemperatureThreshold}
      - name: state
        oid: .6
        type: enum
        mib: CISCO-ENVMON-MIB::ciscoEnvMonTemperatureState
        enum: {1: normal, 2: peringatan, 3: kritis, 4: shutdown, 5: tidak terpasang, 6: sensor gagal}
  alerts:
    - {key: critical, name: Suhu Cisco kritis, field: state, op: "==", value: kritis, severity: critical}

- key: cisco.env_fan
  name: Kipas Cisco
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [cisco]}
  definition:
    table: .1.3.6.1.4.1.9.9.13.1.4.1
    label: descr
    fields:
      - {name: descr, oid: .2, type: text, mib: CISCO-ENVMON-MIB::ciscoEnvMonFanStatusDescr}
      - name: state
        oid: .3
        type: enum
        mib: CISCO-ENVMON-MIB::ciscoEnvMonFanState
        enum: {1: normal, 2: peringatan, 3: gagal, 4: shutdown, 5: tidak terpasang, 6: gagal}
  alerts:
    - {key: failed, name: Kipas gagal, field: state, op: "==", value: gagal, severity: critical}

- key: cisco.env_psu
  name: Catu daya Cisco
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [cisco]}
  definition:
    table: .1.3.6.1.4.1.9.9.13.1.5.1
    label: descr
    fields:
      - {name: descr, oid: .2, type: text, mib: CISCO-ENVMON-MIB::ciscoEnvMonSupplyStatusDescr}
      - name: state
        oid: .3
        type: enum
        mib: CISCO-ENVMON-MIB::ciscoEnvMonSupplyState
        enum: {1: normal, 2: peringatan, 3: gagal, 4: shutdown, 5: tidak terpasang, 6: gagal}
      - {name: source, oid: .4, type: enum, enum: {1: tidak diketahui, 2: AC, 3: DC, 4: eksternal, 5: redundan internal}, mib: CISCO-ENVMON-MIB::ciscoEnvMonSupplySource}
  alerts:
    - {key: failed, name: PSU gagal, field: state, op: "==", value: gagal, severity: critical}

- key: cisco.stack
  name: Stack Cisco
  version: 1
  kind: table
  interval: 120
  scope: {vendors: [cisco]}
  definition:
    table: .1.3.6.1.4.1.9.9.500.1.2.1.1
    label: number
    fields:
      - {name: number, oid: .1, type: gauge, mib: CISCO-STACKWISE-MIB::cswSwitchNumCurrent}
      - {name: role, oid: .3, type: enum, enum: {1: master, 2: member, 3: bukan anggota, 4: standby}, mib: CISCO-STACKWISE-MIB::cswSwitchRole}
      - name: state
        oid: .6
        type: enum
        mib: CISCO-STACKWISE-MIB::cswSwitchState
        enum: {1: waiting, 2: progressing, 3: added, 4: ready, 5: SDM mismatch, 6: version mismatch,
               7: feature mismatch, 8: new master init, 9: provisioned, 10: invalid, 11: removed}
      - {name: mac, oid: .7, type: mac, mib: CISCO-STACKWISE-MIB::cswSwitchMacAddress}
  alerts:
    - {key: not_ready, name: Anggota stack tidak ready, field: state, op: "!=", value: ready, severity: critical, for_seconds: 300}
```

`internal/pollerpack/packs/standard.yaml`:

```yaml
- key: standard.poe
  name: Anggaran PoE
  version: 1
  kind: table
  interval: 120
  scope: {all: true}
  definition:
    table: .1.3.6.1.2.1.105.1.3.1.1
    graph: [consumption, usage]
    fields:
      - {name: power, oid: .2, type: gauge, unit: W, mib: POWER-ETHERNET-MIB::pethMainPsePower}
      - {name: status, oid: .3, type: enum, enum: {1: menyala, 2: mati, 3: rusak}, mib: POWER-ETHERNET-MIB::pethMainPseOperStatus}
      - {name: consumption, oid: .4, type: gauge, unit: W, mib: POWER-ETHERNET-MIB::pethMainPseConsumptionPower}
      - {name: usage, type: gauge, formula: consumption/power*100, unit: "%"}
  alerts:
    - {key: faulty, name: PSE PoE rusak, field: status, op: "==", value: rusak, severity: critical}
    - {key: budget, name: Anggaran PoE hampir habis, field: usage, op: ">", threshold: 90, severity: warning, for_seconds: 600}

- key: standard.poe_ports
  name: Port PoE
  version: 1
  kind: table
  interval: 300
  scope: {all: true}
  definition:
    table: .1.3.6.1.2.1.105.1.1.1
    label: port
    count: true
    fields:
      - {name: group, type: gauge, index: "1", hidden: true}
      - {name: port, type: gauge, index: "2"}
      - {name: admin, oid: .3, type: enum, enum: {1: aktif, 2: nonaktif}, mib: POWER-ETHERNET-MIB::pethPsePortAdminEnable}
      - name: detection
        oid: .6
        type: enum
        mib: POWER-ETHERNET-MIB::pethPsePortDetectionStatus
        enum: {1: nonaktif, 2: mencari, 3: menyalurkan daya, 4: gangguan, 5: uji, 6: gangguan}
      - {name: class, oid: .10, type: enum, enum: {1: class 0, 2: class 1, 3: class 2, 4: class 3, 5: class 4}, mib: POWER-ETHERNET-MIB::pethPsePortPowerClassifications}
  alerts:
    - {key: fault, name: Port PoE gangguan, field: detection, op: "==", value: gangguan, severity: warning}
```

`fortigate.ha_mode` (standalone or HA mode) and `fortigate.vdom` (`ha_state`) have enums with no failure value, so they carry no alert. Spec 9 asks for an alert on every enum poller; this exception is deliberate.

If `custompoll.Validate` rejects an entry, fix the entry, not the validator, unless the validator contradicts spec 6.2; record that as a ruling.

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test ./internal/pollerpack -v -count=1 2>&1 | tail -12`
Expected: PASS for all seven tests.

- [ ] **Step 6: Commit** `feat: embedded poller packs for MikroTik, FortiGate, Cisco and PoE`

---

### Task 4: Sync packs into the database

**Files:**
- Create: `internal/pollerpack/sync.go`
- Modify: `internal/store/pollers.go`, `cmd/gncnms/main.go`, `scripts/dev-seed.py`
- Test: `internal/pollerpack/sync_test.go`, `internal/store/pollers_test.go`

**Interfaces:**
- Consumes: `Entry`, `Entry.Poller()`, `Load()` (Task 3).
- Produces:

```go
// UpgradeBuiltin rewrites a builtin poller's name, kind, definition, scope,
// interval_seconds and pack_version by id, keeping enabled. ErrNotFound when
// the row is missing or not builtin.
func (r *Pollers) UpgradeBuiltin(ctx context.Context, p Poller) (Poller, error)

type SyncResult struct{ Created, Upgraded, Skipped []string } // pack keys
func Sync(ctx context.Context, ps *store.Pollers, entries []Entry, log *slog.Logger) (SyncResult, error)
```

- [ ] **Step 1: Write the failing tests**

All in `sync_test.go` on `testutil.NewDB` with two hand-made entries (`t.scalar` v1, `t.table` v1):
- `TestSyncCreatesBuiltins`: empty DB → `Created == [t.scalar, t.table]`; stored rows have `Builtin`, `PackVersion 1`, `Enabled` as the entry says.
- `TestSyncUpgradeKeepsEnabled`: sync v1, `SetEnabled(id, false)`, sync with `t.scalar` v2 renamed → `Upgraded == [t.scalar]`, same id, new name, `Enabled == false`.
- `TestSyncSameVersionNoWrite`: sync twice → second result is empty in all three lists and `updated_at` is unchanged.
- `TestSyncNoDowngrade`: stored v3, entry v2 → no write, empty result.
- `TestSyncSkipsCustomKey`: a non-builtin poller with key `t.scalar` exists → no error, `Skipped == [t.scalar]`, `Created == [t.table]`, the custom poller's name and definition unchanged.
- `TestSyncLeavesCopies`: a non-builtin copy `gnc.copy` of `t.table` plus `t.table` v2 → copy unchanged.

In `internal/store/pollers_test.go`: `TestUpgradeBuiltinRefusesCustom` → `ErrNotFound` for a non-builtin id.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/pollerpack ./internal/store -run 'TestSync|TestUpgradeBuiltin' -v`
Expected: FAIL to compile, `Sync` and `UpgradeBuiltin` undefined.

- [ ] **Step 3: Implement**

- `UpgradeBuiltin`: `UPDATE pollers SET … , updated_at = now() WHERE id = $1 AND builtin RETURNING …`.
- `Sync`: one `List`, map by key. Missing → `Create(e.Poller())`. Builtin with `PackVersion < Version` → `UpgradeBuiltin`. Non-builtin holder of the key → log warn `"poller pack key taken by a GNC poller"` with the key, add to `Skipped`. Builtins whose key is in no pack stay as they are. A store error stops the sync and is returned.
- `main.go`, after the store opens and before `csched` starts: `entries, err := pollerpack.Load()`; on error log it and go on with no packs; otherwise `Sync` and log the counts at info. Keep `entries` for Task 7.
- `scripts/dev-seed.py`: drop `POLLERS`. When an old dev DB still holds `demo.dhcp_leases` or `demo.optical`, delete any rule naming them, then the pollers. Create "Sinyal SFP lemah" with `poller: mikrotik.optical` (Task 7 moves it to the template).

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/pollerpack ./internal/store -count=1 -v 2>&1 | grep -E '^(ok|FAIL|---|.*postgres unavailable)'`
Expected: both packages `ok`, no "postgres unavailable".

- [ ] **Step 5: Commit** `feat: sync builtin poller packs at startup`

---

### Task 5: Simulator data and pack integration test

**Files:**
- Modify: `testdata/snmprec/mikrotik.snmprec`, `fortigate.snmprec`, `cisco.snmprec`
- Create: `internal/testutil/snmpsim.go` (`//go:build integration`), `internal/pollerpack/snmpsim_test.go` (`//go:build integration`), `internal/pollerpack/snmprec_test.go`
- Modify: `internal/custompoll/snmpsim_test.go`, `Makefile`

**Interfaces:**
- Consumes: `Load`, `Entry.Poller`, `custompoll.RunBatch`.
- Produces: `func StartSnmpsim(t testing.TB, port int) string` in `internal/testutil`: starts `.dev/venv/bin/snmpsim-command-responder` on `127.0.0.1:port` with `testdata/snmprec` and a temp cache dir (adds `--process-user=nobody` under root, as the custompoll helper does today), stops it on cleanup, returns the address.

- [ ] **Step 1: Write the failing tests**

- `TestSnmprecSorted` (no build tag): every `testdata/snmprec/*.snmprec` lists OIDs in strictly increasing numeric order (compare sub-identifiers as integers).
- `TestSnmpsimPacks` (integration, port 1163): for each `Load()` entry, community by scope: `mikrotik` → `mikrotik`, `fortinet` → `fortigate`, `cisco` and `all: true` → `cisco`. Run `RunBatch` with only that poller; assert no `Err`, at least one row, and every non-hidden field is non-nil in at least one row.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -count=1 -tags integration ./internal/pollerpack -run 'Snmpsim|Snmprec' -v 2>&1 | tail -20`
Expected: `TestSnmpsimPacks` FAIL naming pollers with no rows (wireless, hotspot, fortigate.*, cisco.stack, standard.*…).

- [ ] **Step 3: Add the records**

Insert in numeric OID order. Types: 2 Integer, 4 string, 4x hex string, 64 IpAddress, 65 Counter32, 66 Gauge32, 67 TimeTicks, 70 Counter64.

mikrotik: wireless client index `220.44.110.1.2.3.5` under `1.3.6.1.4.1.14988.1.1.1.2.1`: `.3` 2|-61, `.8` 66|866700000, `.9` 66|780000000, `.11` 67|360000, `.12` 2|35, `.20` 4|AP-Lantai2. CAPsMAN index `220.44.110.1.2.4.7` under `….1.1.1.5.1`: `.1` 4x|dc2c6e010204, `.3` 67|120000, `.8` 66|300000000, `.9` 66|270000000, `.11` 2|-58, `.12` 4|GNC-Guest. Queue index 1 under `….1.1.2.1.1`: `.2` 4|pelanggan-01, `.8` 70|1234567890, `.9` 70|9876543210, `.14` 65|12, `.15` 65|3. Hotspot index 1 under `….1.1.5.1.1`: `.3` 4|budi, `.5` 64|10.5.50.21, `.6` 4x|dc2c6e0a0b0c, `.7` 2|600, `.8` 2|3000, `.12` 70|123456789, `.13` 70|987654321. PoE index 3 under `….1.1.15.1.1`: `.2` 4|ether3, `.3` 2|3, `.4` 2|240, `.5` 2|180, `.6` 2|43. LTE index 10 under `….1.1.16.1.1`: `.2` 2|-67, `.3` 2|-9, `.4` 2|-95, `.6` 2|7, `.7` 2|12. Optical: `.3.1` 2|0 and `.3.2` 2|0. IKE SA index 1 under `….1.1.20.2.1`: `.7` 2|2, `.8` 67|8640000, `.10` 4|kantor-cabang, `.11` 66|2, `.16` 4x|cb007105.

fortigate: VDOM index 1 under `1.3.6.1.4.1.12356.101.3.2.1.1`: `.2` 4|root, `.4` 2|3, `.5` 66|12, `.6` 66|41, `.7` 66|1534. VPN indexes `1.1` (down) and `2.1` (up) under `….101.12.2.2.1`: `.2` 4|ke-cabang / ke-gudang, `.3` 4|ke-cabang-p2 / ke-gudang-p2, `.4` 64|198.51.100.7 / 198.51.100.9, `.18` 70|5000 / 734003200, `.19` 70|4000 / 524288000, `.20` 2|1 / 2|2. `1.3.6.1.4.1.12356.101.13.1.1.0` 2|3. HA index 1 under `….101.13.2.1.1`: `.2` 4|FG100F0000000001, `.3` 66|9, `.4` 66|38, `.6` 66|1400, `.11` 4|fw-pusat, `.12` 2|1. DHCP `1.3.6.1.4.1.12356.101.23.2.1.1.2.1.1` 2|42.

cisco: PoE port `1.1` under `1.3.6.1.2.1.105.1.1.1`: `.3` 2|1, `.6` 2|3, `.10` 2|5. PSE group 1 under `1.3.6.1.2.1.105.1.3.1.1`: `.2` 66|370, `.3` 2|1, `.4` 66|61. Temperature index 1: `.4` 2|60, `.6` 2|1 (descr and value exist). Fan index 1 under `….9.9.13.1.4.1`: `.2` 4|Fan 1, `.3` 2|1. Supply indexes 1 and 2 under `….9.9.13.1.5.1`: `.2` 4|PSU 1 / PSU 2, `.3` 2|1 / 2|6, `.4` 2|2 / 2|2. Stack index 1001 under `….9.9.500.1.2.1.1`: `.1` 66|1, `.3` 2|1, `.6` 2|4, `.7` 4x|00a0c9112233.

- [ ] **Step 4: Move the helper and wire the Makefile**

Replace the local start code in `internal/custompoll/snmpsim_test.go` with `testutil.StartSnmpsim(t, 1162)`. Makefile `integration`: add `./internal/pollerpack` to the package list.

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test -count=1 ./internal/pollerpack -run Snmprec && make integration 2>&1 | grep -E '^(ok|FAIL|--- )'`
Expected: `ok` for `internal/poller`, `internal/custompoll` and `internal/pollerpack`; `--- PASS: TestSnmpsimPacks`.

- [ ] **Step 6: Commit** `test: simulator data for every pack poller`

---

### Task 6: List pollers only where they have data

**Files:**
- Modify: `internal/store/pollers.go`, `internal/custompoll/run.go`, `internal/api/pollers.go`
- Test: `internal/store/pollers_test.go`, `internal/custompoll/run_test.go`, `internal/api/pollers_test.go`, `internal/api/pollerrules_test.go`

**Interfaces:**
- Produces: `func (r *Pollers) WithRows(ctx context.Context, deviceIDs []int64) (map[int64]map[int64]bool, error)`: device id → poller ids that have stored rows. No query for an empty slice.
- Produces: `func (s *Server) pollersWithData(ctx context.Context, scope store.Scope) ([]store.Poller, error)`: enabled pollers that match a non-disabled device in scope and have rows on that device. Task 7 uses it.
- `checkPollerRule` and `pollersFor` keep their assignment-based behaviour.

- [ ] **Step 1: Write the failing tests**

- `TestPollersWithRows` (store): rows for (d1, p1) only → `{d1: {p1: true}}`; empty input → empty map.
- `TestRunScalarsAllNilNoRow` (custompoll): every OID of a scalar poller returns noSuchObject → `Rows` is empty and `Err` is nil; one non-nil value → one row as before.
- `TestDevicePollersOnlyWithRows` (api): two pollers match the device, rows exist for one → `GET /devices/{id}/pollers` lists only that one.
- `TestAvailablePollersOnlyWithRows` (api): same setup → `GET /pollers/available?tenant=` lists only that one.
- `TestDevicePollerRowsHidesEmpty` (api): a poller with zero rows and an error state is absent for the tenant viewer and present for noc.
- Existing fixtures that expect a poller in `/pollers/available` (around `pollers_test.go:244` and in `pollerrules_test.go`) insert a row with `ReplaceRows` first; rule creation stays green without rows.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/store ./internal/custompoll ./internal/api -run 'WithRows|AllNilNoRow|OnlyWithRows|HidesEmpty' -v 2>&1 | grep -E '^(---|FAIL|ok)'`
Expected: FAIL on all five.

- [ ] **Step 3: Implement**

- `WithRows`: `SELECT DISTINCT device_id, poller_id FROM poller_rows WHERE device_id = ANY($1)`.
- `runScalars`: append the row only when at least one OID field value is non-nil.
- `devicePollers`, `availablePollers`: filter through `WithRows` / `pollersWithData`.
- `devicePollerRows`: skip snapshots with no rows unless the caller is staff and `State.Error` is non-empty.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `make unit 2>&1 | grep -E 'FAIL|postgres unavailable|^ok'`
Expected: only `ok` lines, none `FAIL` or "postgres unavailable".

- [ ] **Step 5: Commit** `feat: show pollers only where they returned data`

---

### Task 7: Ready-made rule templates (backend)

**Files:**
- Create: `internal/db/migrations/0005_rule_templates.sql`, `internal/api/templates.go`
- Modify: `internal/store/rules.go`, `internal/api/server.go`, `cmd/gncnms/main.go`, `scripts/dev-seed.py`
- Test: `internal/store/rules_test.go`, `internal/api/templates_test.go`

**Interfaces:**
- Consumes: `pollerpack.Template`, `pollerpack.Templates` (Task 3); `pollersWithData` (Task 6); `checkPollerRule`, `tenantFor`, `auth.CanWrite`.
- Produces:
  - `store.Rule.Template string` with `json:"template,omitempty"`; `Rules.Create` stores it (`NULLIF($n,'')`), reads use `COALESCE(template,'')`, `Rules.Update` never changes it; a second rule with the same tenant and template → `ErrConflict`.
  - `func (r *Rules) ByTemplate(ctx context.Context, tenantID int64) (map[string]Rule, error)`.
  - `api.Server.Templates []pollerpack.Template`.
  - `GET /api/v1/rules/templates?tenant=N` → `[]templateView`; `PUT /api/v1/rules/templates/{key}` with `{"tenant_id":N,"enabled":bool}` → `templateView`.

```go
type templateView struct {
	Key        string           `json:"key"`
	Name       string           `json:"name"`
	Poller     string           `json:"poller"`
	PollerName string           `json:"poller_name"`
	Params     store.RuleParams `json:"params"`
	Severity   string           `json:"severity"`
	RuleID     int64            `json:"rule_id,omitempty"`
	Enabled    bool             `json:"enabled"`
}
```

Migration:

```sql
ALTER TABLE alert_rules ADD COLUMN template TEXT;
CREATE UNIQUE INDEX alert_rules_tenant_template ON alert_rules (tenant_id, template) WHERE template IS NOT NULL;
```

- [ ] **Step 1: Write the failing tests**

`templates_test.go` (server with `Templates` from two hand-made entries: `t.optical` with alerts `weak` and `loss`, `t.fw` with `down`; tenant A has a device matching `t.optical` with rows; nothing matches `t.fw`):
- `TestRuleTemplatesListOnlyWithData`: as tenant A admin → keys `t.optical.weak`, `t.optical.loss`; both `enabled:false`, no `rule_id`.
- `TestRuleTemplateEnableCreatesRule`: PUT `t.optical.weak` `{enabled:true}` → 200, `rule_id` set; `GET /rules` has one rule with `template:"t.optical.weak"`, kind `poller_value`, the template's params and severity; PUT `{enabled:false}` → same `rule_id`, disabled, still one rule.
- `TestRuleTemplateDeleteResets`: after enabling, `DELETE /rules/{id}` → the template lists again without `rule_id`, `enabled:false`.
- `TestRuleTemplateViewerForbidden`: tenant viewer PUT → 403, no rule.
- `TestRuleTemplateUnassignedPoller`: tenant A admin PUT `t.fw.down` → 400, no rule.
- `TestRuleTemplateOtherTenant`: tenant A admin PUT with `tenant_id` of B → 403; GET with `tenant=B` → 403.
- `TestRuleTemplateUnknownKey`: PUT `nope.x` → 404.
- `TestRuleTemplateDisableWithoutRule`: PUT `{enabled:false}` when no rule exists → 200, no rule created.

`rules_test.go`: `TestRuleTemplateUnique`: two `Create` calls with the same tenant and template → second is `ErrConflict`.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/api ./internal/store -run 'RuleTemplate' -v 2>&1 | grep -E '^(---|FAIL|ok)'`
Expected: FAIL to compile, `Template` field and `Server.Templates` undefined.

- [ ] **Step 3: Implement**

- Store changes as in Interfaces; `Create` maps the unique violation through the existing `conflict` helper.
- `listRuleTemplates`: `tenantFor`; templates whose poller is in `pollersWithData(Scope{TenantIDs:[tid]})`, plus any with a rule in `ByTemplate(tid)`; view fields from the template and the rule.
- `setRuleTemplate`: `tenantFor`; `CanWrite` else 403; unknown key 404. Rule exists → `Rules.Update` with only `Enabled` changed. No rule and `enabled:false` → return the view. Otherwise `checkPollerRule(tid, params)` (400 with its message), then `Create` with `Name`, `Kind: alerting.KindPollerValue`, params, severity, `Enabled: true`, `Template: key`; on `ErrConflict` re-read and update. Audit `rule.template` with the rule as target; `rulesChanged(tid)`.
- Routes beside the rule routes: `r.Get("/rules/templates", …)`, `r.Put("/rules/templates/{key}", …)`.
- `main.go`: `Templates: pollerpack.Templates(entries)`.
- `dev-seed.py`: replace the "Sinyal SFP lemah" POST with `PUT /rules/templates/mikrotik.optical.weak {"tenant_id": demo, "enabled": true}`; skip when the template already lists `enabled: true`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `make unit 2>&1 | grep -E 'FAIL|postgres unavailable|^ok' | tail -30`
Expected: every line `ok`, none `FAIL` or "postgres unavailable".

- [ ] **Step 5: Commit** `feat: ready-made alert rules from poller packs`

---

### Task 8: Ready-made rules on the Rules page

**Files:**
- Create: `web/src/components/RuleTemplates.tsx`
- Modify: `web/src/pages/Rules.tsx`, `web/src/api.ts`, `web/src/components/pollerData.ts`, `web/src/i18n/id.ts`, `web/src/i18n/en.ts`, `scripts/ui-smoke.mjs`
- Test: `web/src/components/pollerData.test.mjs`

**Interfaces:**
- Consumes: the two endpoints and `templateView` (Task 7); `ruleCondition(p: RuleParams)` in `pollerData.ts`.
- Produces: `RuleTemplate` type in `api.ts` (mirrors `templateView`); `Rule.template?: string`; `templateCondition(t: RuleTemplate): string` in `pollerData.ts`: `ruleCondition(t.params)` followed by `", selama N detik"` when `for_seconds > 0`.

- [ ] **Step 1: Write the failing test**

- `templateCondition({params:{field:"status", op:"==", value:"down", for_seconds:120}, …})` → `"status == down, selama 120 detik"`; with `for_seconds: 0` and `threshold: -25`, `op: "<"`, `field: "rx_dbm"` → `"rx_dbm < -25"`.

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd web && npm test 2>&1 | tail -5`
Expected: FAIL, `templateCondition` is not exported.

- [ ] **Step 3: Implement**

- `RuleTemplates` panel above the rule list, shown when a tenant is selected (`useSession().tenant !== 0`): title `ru.templates` ("Aturan siap pakai"), help `ru.templatesHelp` ("Aturan bawaan dari paket poller. Nyalakan yang dibutuhkan; perangkat tanpa data poller tidak muncul di sini."), one row per template with name, poller name, `templateCondition`, severity badge, and a switch for users who can write (others see the state as text). Toggling PUTs and reloads the template list and the rule list. Empty list shows `ru.templatesEmpty` ("Belum ada poller paket yang mengirim data untuk pelanggan ini.").
- Rule list: rules with `template` get a tag `ru.templateTag` ("siap pakai").
- `scripts/ui-smoke.mjs`: as admin, open Aturan with tenant "PT Demo Nusantara" selected and wait for the "Aturan siap pakai" panel to contain "Sinyal SFP lemah" with its switch on.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `cd web && npm test 2>&1 | tail -3 && npm run typecheck && npm run build >/dev/null && echo built`
Expected: all tests pass, typecheck exits 0, `built`.

- [ ] **Step 5: Commit** `feat: switch ready-made rules on from the Rules page`

---

### Task 9: Docs and end-to-end verification

**Files:**
- Modify: `README.md`

- [ ] **Step 1: Update the README**

Under "Fitur versi ini", add a bullet: builtin poller packs for MikroTik (DHCP, hotspot, wireless, CAPsMAN, SFP, PoE, LTE, IPsec, simple queue), FortiGate (HA, VPN, VDOM, DHCP), Cisco (suhu, kipas, PSU, stack) and standard PoE, with ready-made alert rules a tenant switches on. Under "Roadmap", note that Ruijie and Aruba packs follow after a short design.

- [ ] **Step 2: Run the whole suite**

Run: `make test 2>&1 | tail -15`
Expected: exit 0; Go packages `ok` including `internal/pollerpack`; `TestSnmpsimPacks` passes; web tests all pass; no "postgres unavailable".

- [ ] **Step 3: Run the dev stack and smoke**

Run: `GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start && make smoke; bash scripts/dev-stack.sh stop`
Expected: `ui smoke ok`. The stack log shows the pack sync creating 20 pollers on a fresh DB and 0 on the next start.

- [ ] **Step 4: Commit** `docs: poller packs in the README`
