# Ruijie and Aruba Instant Poller Packs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Builtin poller packs for Ruijie RGOS switches and Aruba Instant clusters, aimed at devices by their detected OS.

**Architecture:** A poller's scope gains an `os` list, matched against the OS that vendor detection stores on each device (`rgos`, `aruba-instant`). Two new embedded YAML packs (`ruijie.yaml`, `aruba.yaml`) use it. They sync into the database at start, show tables and graphs on the device page, and bring disabled ready-made rules. Simulator data and tests follow the stage 1b pattern.

**Tech Stack:** Go (module `gncnms`, gosnmp, pgx), YAML packs embedded via `internal/pollerpack`, snmpsim for integration tests, React 19 + TypeScript (node --test), Playwright smoke.

**Spec:** `docs/superpowers/specs/2026-12-21-ruijie-aruba-packs-design.md`. It extends section 9 of `docs/superpowers/specs/2026-12-20-fase1-poller-universal-design.md`.

**Branch:** `feat/ruijie-aruba-packs`, cut from `feat/gnc-nms-mvp`.

## Global Constraints

- No new Go or npm dependencies. No migration: scope is stored as JSON.
- No poller-engine change other than the OS scope (spec §2).
- Code and comments are in English. Pack names, enum labels and alert names are in Indonesian, exactly as written in this plan.
- UI copy is Indonesian-first. `web/src/i18n/id.ts` is canonical, and `en.ts` must carry the same keys (`npm run typecheck` enforces this).
- OS values are exactly `rgos` and `aruba-instant`, the strings `internal/vendor/detect.go` stores.
- Pack keys:
  - `ruijie.optical`, `ruijie.fans`, `ruijie.power`, `ruijie.temperature`
  - `aruba.instant_aps`, `aruba.instant_radios`, `aruba.instant_ssids`
- Every builtin alert is disabled by default (the pack loader already does this).
- Edit the simulator files `testdata/snmprec/*.snmprec` directly, keeping OIDs in strict numeric order (`TestSnmprecSorted`).
  - Do not rerun `scripts/gen-snmprec.py`. It predates the stage 1b rows and would drop them.
- Commit by path: `git add -- <paths> && git commit -q -m "<msg>" -- <paths>`.
  - Every message ends with:

    ```
    Co-Authored-By: <the attribution line your harness gives>
    Claude-Session: https://claude.ai/code/session_012xMYtvuSQGaAT8uMtnpxyd
    ```

- Go tests that touch the API need the dev database: run `bash scripts/dev-db.sh` once first.

## Review Focus

1. **Ruijie SFP port without DDM** (RX/TX `-10000`, temperature `0`): it must have no `rx_dbm`, `tx_dbm` or `temperature` value, so "Sinyal SFP lemah" can never fire for it. Pinned in Task 3 (formula test and simulator test).
2. **Device whose OS is not detected yet** (empty `os`): it must not match an OS scope, and a blank OS entry must be rejected at validation. Pinned in Task 1.
3. **Copy-and-edit of an OS-scoped builtin poller**: the form must send the OS back. Otherwise the copy silently widens to "no OS". Pinned in Task 2 (round trip).
4. **Instant pack on other Aruba families**: it must not match `arubaos` or `arubaos-cx` devices, and the Ruijie pack must not match other OSes. Pinned in Tasks 3 and 4 (`TestLoadEmbeddedPacks`).
5. **NOC user setting an OS scope**: answered 403, like a vendor scope, because it reaches every tenant. Pinned in Task 1 (API test).

---

### Task 1: OS as a scope target

**Files:**
- Modify: `internal/store/pollers.go`
- Modify: `internal/custompoll/scope.go`
- Modify: `internal/custompoll/definition.go`
- Test: `internal/custompoll/scope_test.go`
- Test: `internal/custompoll/definition_test.go`
- Test: `internal/pollerpack/pack_test.go`
- Test: `internal/api/pollers_test.go`

**Interfaces:**
- Produces:
  - `store.PollerScope.OS []string` with JSON tag `os,omitempty`, placed after `Models`.
  - `custompoll.Matches(sc, d)` also returns true when some `sc.OS` entry equals `d.OS` under `strings.EqualFold` and `d.OS != ""`.
  - `custompoll.CrossTenant(sc)` is also true when `len(sc.OS) > 0`.
  - `custompoll.Validate` reports blank OS entries under the error key `"scope.os"`.

- [ ] **Step 1: Write the failing tests**
  - `scope_test.go` `TestMatches`:
    - Give the shared device `OS: "routeros"`.
    - Add cases:
      - `{"os case-insensitive", store.PollerScope{OS: []string{"RouterOS"}}, true}`
      - `{"os miss", store.PollerScope{OS: []string{"rgos"}}, false}`
      - `{"exclude wins over os", store.PollerScope{OS: []string{"routeros"}, ExcludeTenants: []int64{7}}, false}`
    - After the loop, assert that both of these are false:
      - `Matches(store.PollerScope{OS: []string{"routeros"}}, store.Device{TenantID: 7})`
      - `Matches(store.PollerScope{OS: []string{""}}, store.Device{TenantID: 7})`
  - `scope_test.go` `TestCrossTenant`: add `{OS: []string{"rgos"}}` to the must-be-cross-tenant list.
  - `definition_test.go` validation table: add `{"blank os", func(p *store.Poller) { p.Scope.OS = []string{" "} }, "scope.os"}`.
  - `pack_test.go`: add `TestLoadFSScopeOS`. It loads `validYAML` with `scope: {all: true}` replaced by `scope: {os: [rgos]}` and asserts `entries[0].Poller().Scope.OS` equals `[]string{"rgos"}`.
  - `pollers_test.go` `TestPollerPermissions`: next to the "noc vendors" check, add the same check with `pollerBody("noc.os", map[string]any{"os": []string{"rgos"}})`, expecting 403 (`t.Fatalf("noc os: %d", code)`).

- [ ] **Step 2: Run the tests to verify they fail**

  Run: `cd /home/user/gnc-nms && go test ./internal/custompoll/ ./internal/pollerpack/ -run 'TestMatches|TestCrossTenant|TestValidate|TestLoadFSScopeOS' 2>&1 | tail -20`

  Expected: build failure `unknown field OS in struct literal of type store.PollerScope`.

- [ ] **Step 3: Implement**
  - Add the `OS` field.
  - Add the OS loop in `Matches` after the vendor loop.
  - Add `len(sc.OS) > 0` to `CrossTenant`.
  - In `Validate`, after the model-glob loop: a blank (`strings.TrimSpace(o) == ""`) entry sets `errs["scope.os"] = "OS tidak boleh kosong"` and stops checking.

- [ ] **Step 4: Run the tests to verify they pass**

  Run: `cd /home/user/gnc-nms && bash scripts/dev-db.sh && go test ./internal/custompoll/ ./internal/pollerpack/ ./internal/api/ 2>&1 | tail -5`

  Expected: `ok` for all three packages.

- [ ] **Step 5: Commit**

  Paths: the seven files above. Message: `feat: OS as a poller scope target`.

### Task 2: OS in the poller form

**Files:**
- Modify: `web/src/api.ts`
- Modify: `web/src/components/pollerData.ts`
- Modify: `web/src/components/PollerForm.tsx`
- Modify: `web/src/i18n/id.ts`
- Modify: `web/src/i18n/en.ts`
- Test: `web/src/components/pollerData.test.mjs`

**Interfaces:**
- Consumes: the scope JSON key `os` (Task 1).
- Produces:
  - `PollerScope.os?: string[]`
  - `ScopeDraft.os: string` (comma-separated as typed, like `vendors`)
  - `scopeSummary` adds `t("po.scopeOS", { list })` after the models part.

- [ ] **Step 1: Write the failing tests** in `pollerData.test.mjs`
  - In `"fromPoller(toPayload(draft)) gives the draft back"`, set the draft scope to `os: "aruba-instant, rgos"`. The existing `deepEqual` then proves the round trip.
  - New test `"the payload carries os only when set"`:
    - `toPayload({ ...emptyDraft("table"), scope: { ...emptyDraft("table").scope, os: " rgos , aruba-instant " } }).scope.os` deep-equals `["rgos", "aruba-instant"]`.
    - `"os" in toPayload(emptyDraft("table")).scope` is `false`.
  - In `"scopeSummary says where a poller runs"`, add `assert.equal(scopeSummary({ os: ["rgos"] }, t), "OS rgos");`.

- [ ] **Step 2: Run the tests to verify they fail**

  Run: `cd /home/user/gnc-nms/web && npm test 2>&1 | tail -15`

  Expected: the round-trip and new tests fail (`os` is missing from the payload and the summary).

- [ ] **Step 3: Implement**
  - `api.ts`: add `os?: string[]` to `PollerScope`.
  - `pollerData.ts`:
    - `ScopeDraft.os`.
    - `emptyDraft` scope gets `os: ""`.
    - `toPayload` scope gets `os: list(d.scope.os)`.
    - `fromPoller` gets `os: (s.os ?? []).join(", ")`.
    - `scopeSummary` gets the OS part.
  - `PollerForm.tsx`: a `Field` labelled `t("po.os")` with help `t("po.osHelp")`. Place it between Model and Tag perangkat, with `<FieldErr text={fe("scope.os")} />`, following the Model field.
  - i18n:

    | Key | id | en |
    |---|---|---|
    | `po.os` | `"OS"` | `"OS"` |
    | `po.osHelp` | `"OS hasil deteksi, pisahkan dengan koma, mis. rgos, aruba-instant"` | `"Detected OS, comma-separated, e.g. rgos, aruba-instant"` |
    | `po.scopeOS` | `"OS {list}"` | `"OS {list}"` |

- [ ] **Step 4: Run the tests to verify they pass**

  Run: `cd /home/user/gnc-nms/web && npm test 2>&1 | tail -5 && npm run typecheck 2>&1 | tail -3`

  Expected: all tests pass (38 before this task plus the new one), and typecheck exits 0.

- [ ] **Step 5: Commit**

  Paths: the six files above. Message: `feat: OS field in the poller form`.

### Task 3: Ruijie pack

**Files:**
- Create: `internal/pollerpack/packs/ruijie.yaml`
- Modify: `testdata/snmprec/ruijie.snmprec`
- Test: `internal/pollerpack/pack_test.go`
- Test: `internal/pollerpack/snmpsim_test.go`

**Interfaces:**
- Consumes: `scope: {os: [...]}` (Task 1), and `custompoll.ParseFormula(src string, allowed map[string]bool) (*Expr, error)` with `(*Expr).Eval(map[string]float64) (float64, bool)`.
- Produces: the 4 pollers and 5 templates below, used by Task 5's smoke test.

- [ ] **Step 1: Write the failing tests**
  - `pack_test.go` `TestLoadEmbeddedPacks`:
    - Add the four `ruijie.*` keys to `want`.
    - Change the template count to 20 (`"templates = %d, want 20"`).
    - In the entry loop, for keys with prefix `ruijie.`, assert all of:
      - `Matches(p.Scope, store.Device{Vendor: "ruijie", OS: "RGOS"})` is true
      - `Matches(p.Scope, store.Device{Vendor: "ruijie"})` is false
      - `Matches(p.Scope, store.Device{Vendor: "mikrotik", OS: "routeros"})` is false
  - `pack_test.go`: new `TestPackFormulas`. It loads the embedded packs and, for a named poller and field, parses the field's formula with every field name of that poller allowed, then evaluates it.
    - Write a small helper `evalField(t, entries, key, field string, vars map[string]float64) (float64, bool)`.
    - Table:

      | Poller | Field | Vars | Want |
      |---|---|---|---|
      | `ruijie.optical` | `rx_dbm` | `{"rx": -10000}` | not ok |
      | `ruijie.optical` | `rx_dbm` | `{"rx": -612}` | `-6.12` (within 1e-9) |
      | `ruijie.optical` | `tx_dbm` | `{"tx": -10000}` | not ok |
      | `ruijie.optical` | `temperature` | `{"temp_raw": 0}` | not ok |
      | `ruijie.optical` | `temperature` | `{"temp_raw": 38}` | `38` |

    - Task 4 adds rows to this table.
  - `snmpsim_test.go` `TestSnmpsimPacks` (integration tag): inside the loop, when `e.Key == "ruijie.optical"`, also assert:
    - the row with `Index == "26"` has `Values["rx_dbm"] == nil` and `Values["temperature"] == nil`;
    - the row with `Index == "25"` has an `rx_dbm` float64 between -7 and -5.

    These assertions go in the existing test because the package starts snmpsim once, on port 1163.
  - `snmpsim_test.go` `community()`: no change is needed (`ruijie` is the file name). Update its comment to list `ruijie` and `aruba`.

- [ ] **Step 2: Run the tests to verify they fail**

  Run: `cd /home/user/gnc-nms && go test ./internal/pollerpack/ -run 'TestLoadEmbeddedPacks|TestPackFormulas' 2>&1 | tail -10`

  Expected: FAIL (keys missing, templates = 15, and `ruijie.optical` not found).

- [ ] **Step 3: Create `internal/pollerpack/packs/ruijie.yaml`**

  The values come from spec §5:

  ```yaml
  # Ruijie RGOS switches: RUIJIE-FIBER-MIB and RUIJIE-SYSTEM-MIB.
  - key: ruijie.optical
    name: Optik SFP Ruijie
    version: 1
    kind: table
    interval: 120
    scope: {os: [rgos]}
    definition:
      table: ".1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1"
      label: port
      graph: [rx_dbm, tx_dbm]
      fields:
        - {name: port, oid: ".2", type: text, mib: RUIJIE-FIBER-MIB::ruijieFiberPortDescr}
        - {name: rx, oid: ".76", type: gauge, hidden: true, mib: RUIJIE-FIBER-MIB::ruijieFiberRXpower}
        - {name: tx, oid: ".81", type: gauge, hidden: true, mib: RUIJIE-FIBER-MIB::ruijieFiberTXpower}
        - {name: temp_raw, oid: ".17", type: gauge, hidden: true, mib: RUIJIE-FIBER-MIB::ruijieFiberTemp}
        # Power is in 0.01 dBm and -10000 means no reading: 0/(rx+10000)
        # divides by zero there, which leaves no value instead of -100 dBm.
        - {name: rx_dbm, type: gauge, formula: rx/100 + 0/(rx+10000), unit: dBm}
        - {name: tx_dbm, type: gauge, formula: tx/100 + 0/(tx+10000), unit: dBm}
        # 0 means the module has no DDM: no value rather than 0 °C.
        - {name: temperature, type: gauge, formula: temp_raw + 0/temp_raw, unit: °C}
        - {name: rx_status, oid: ".34", type: enum, enum: {1: tidak diketahui, 2: normal, 3: peringatan, 4: alarm}, mib: RUIJIE-FIBER-MIB::ruijieFiberRXpowerStatus}
    alerts:
      - {key: weak, name: Sinyal SFP lemah, field: rx_dbm, op: "<", threshold: -25, severity: warning}
      - {key: rx_alarm, name: Daya terima SFP alarm, field: rx_status, op: "==", value: alarm, severity: critical}

  - key: ruijie.fans
    name: Kipas Ruijie
    version: 1
    kind: table
    interval: 300
    scope: {os: [rgos]}
    definition:
      table: ".1.3.6.1.4.1.4881.1.1.10.2.1.1.43.1"
      label: fan
      graph: [speed]
      fields:
        - {name: fan, type: text, index: "1-3"}
        - {name: status, oid: ".4", type: enum, enum: {1: tidak terpasang, 2: gangguan, 3: siaga, 4: normal, 5: gangguan, 6: tidak diketahui}, mib: RUIJIE-SYSTEM-MIB::ruijieSystemFanStatus}
        - {name: speed, oid: ".6", type: gauge, unit: RPM, mib: RUIJIE-SYSTEM-MIB::ruijieSystemFanStatusSpeed}
    alerts:
      - {key: fault, name: Kipas Ruijie gangguan, field: status, op: "==", value: gangguan, severity: critical}

  - key: ruijie.power
    name: PSU Ruijie
    version: 1
    kind: table
    interval: 300
    scope: {os: [rgos]}
    definition:
      table: ".1.3.6.1.4.1.4881.1.1.10.2.1.1.41.1"
      label: psu
      fields:
        - {name: psu, type: text, index: "1-2"}
        - {name: status, oid: ".3", type: enum, enum: {1: tidak terpasang, 2: gangguan, 3: siaga, 4: normal, 5: gangguan, 6: tidak diketahui}, mib: RUIJIE-SYSTEM-MIB::ruijieSystemElectricalInformationStatus}
    alerts:
      - {key: fault, name: PSU Ruijie gangguan, field: status, op: "==", value: gangguan, severity: critical}

  - key: ruijie.temperature
    name: Suhu Ruijie
    version: 1
    kind: table
    interval: 300
    scope: {os: [rgos]}
    definition:
      table: ".1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1"
      label: name
      graph: [current]
      fields:
        - {name: name, oid: ".4", type: text, mib: RUIJIE-SYSTEM-MIB::ruijieSystemMultipleTemperatureName}
        - {name: current, oid: ".5", type: gauge, unit: °C, mib: RUIJIE-SYSTEM-MIB::ruijieSystemMultipleTemperatureCurrent}
        - {name: status, oid: ".8", type: enum, enum: {1: normal, 2: peringatan, 3: kritis, 4: gagal}, mib: RUIJIE-SYSTEM-MIB::ruijieSystemMultipleTemperatureStatus}
    alerts:
      - {key: hot, name: Suhu Ruijie tidak normal, field: status, op: "!=", value: normal, severity: warning, for_seconds: 300}
  ```

- [ ] **Step 4: Add the simulator rows to `testdata/snmprec/ruijie.snmprec`**

  Insert each line at its numeric OID position:
  - the `.41` and `.43` rows before the existing `…2.1.1.44.1.4.1` row;
  - the `.44` rows next to their siblings;
  - the `.105` rows at the end of the file.

  ```
  1.3.6.1.4.1.4881.1.1.10.2.1.1.41.1.3.1.1|2|4
  1.3.6.1.4.1.4881.1.1.10.2.1.1.41.1.3.1.2|2|1
  1.3.6.1.4.1.4881.1.1.10.2.1.1.43.1.4.1.1.1|2|4
  1.3.6.1.4.1.4881.1.1.10.2.1.1.43.1.4.1.2.1|2|4
  1.3.6.1.4.1.4881.1.1.10.2.1.1.43.1.6.1.1.1|2:numeric|function=sin,rate=0.01,scale=200,offset=5400
  1.3.6.1.4.1.4881.1.1.10.2.1.1.43.1.6.1.2.1|2:numeric|function=sin,rate=0.01,scale=200,offset=5600
  1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.4.2|4|CPU
  1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.5.2|2:numeric|function=sin,rate=0.01,scale=3,offset=55
  1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.8.1|2|1
  1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.8.2|2|1
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.2.25|4|TenGigabitEthernet 0/25
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.2.26|4|TenGigabitEthernet 0/26
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.17.25|2:numeric|function=sin,rate=0.01,scale=2,offset=38
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.17.26|2|0
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.34.25|2|2
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.34.26|2|1
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.76.25|2:numeric|function=sin,rate=0.01,scale=50,offset=-612,min=-662,initial=0
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.76.26|2|-10000
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.81.25|2:numeric|function=sin,rate=0.01,scale=30,offset=-245,min=-275,initial=0
  1.3.6.1.4.1.4881.1.1.10.2.105.1.1.1.81.26|2|-10000
  ```

  The second temperature sensor also appears in the device health readings (the Ruijie driver reads every row of that table). That is intended.

- [ ] **Step 5: Run the tests to verify they pass**

  Run: `cd /home/user/gnc-nms && go test ./internal/pollerpack/ 2>&1 | tail -3 && go test -tags integration ./internal/pollerpack/ ./internal/poller/ 2>&1 | tail -5`

  Expected: `ok` for each run. `TestSnmprecSorted`, `TestSnmpsimPacks` passes, including every visible Ruijie field having a value in some row and the no-DDM row assertions.

- [ ] **Step 6: Commit**

  Paths: the four files above. Message: `feat: Ruijie poller pack`.

### Task 4: Aruba Instant pack

**Files:**
- Create: `internal/pollerpack/packs/aruba.yaml`
- Modify: `testdata/snmprec/aruba.snmprec`
- Test: `internal/pollerpack/pack_test.go`

**Interfaces:**
- Consumes: `evalField` and `TestPackFormulas` (Task 3).
- Produces: the 3 pollers and 4 templates below, used by Task 5's smoke test.

- [ ] **Step 1: Write the failing tests**
  - `TestLoadEmbeddedPacks`:
    - Add the three `aruba.instant_*` keys.
    - Change the template count to 24.
    - For keys with prefix `aruba.instant_`, assert:
      - `Matches(p.Scope, store.Device{Vendor: "aruba", OS: "aruba-instant"})` is true
      - it is false for `OS: "arubaos"` and for `OS: "arubaos-cx"`
  - `TestPackFormulas` rows:

    | Poller | Field | Vars | Want |
    |---|---|---|---|
    | `aruba.instant_aps` | `memory` | `{"mem_total": 1000, "mem_free": 250}` | `75` |
    | `aruba.instant_aps` | `memory` | `{"mem_total": 0, "mem_free": 0}` | not ok |
    | `aruba.instant_radios` | `noise` | `{"noise_raw": 95}` | `-95` |
    | `aruba.instant_radios` | `noise` | `{"noise_raw": -92}` | `-92` |

- [ ] **Step 2: Run the tests to verify they fail**

  Run: `cd /home/user/gnc-nms && go test ./internal/pollerpack/ -run 'TestLoadEmbeddedPacks|TestPackFormulas' 2>&1 | tail -10`

  Expected: FAIL (keys missing, templates = 20).

- [ ] **Step 3: Create `internal/pollerpack/packs/aruba.yaml`**

  The values come from spec §6:

  ```yaml
  # Aruba Instant clusters, polled through the virtual controller (AI-AP-MIB).
  # One GNC device is one cluster: the tables list every AP in it.
  - key: aruba.instant_aps
    name: AP Aruba Instant
    version: 1
    kind: table
    interval: 120
    scope: {os: [aruba-instant]}
    definition:
      table: ".1.3.6.1.4.1.14823.2.3.3.1.2.1.1"
      label: name
      count: true
      graph: [cpu, memory]
      fields:
        - {name: mac, type: mac, index: "1-6"}
        - {name: name, oid: ".2", type: text, mib: AI-AP-MIB::aiAPName}
        - {name: ip, oid: ".3", type: ip, mib: AI-AP-MIB::aiAPIPAddress}
        - {name: model, oid: ".6", type: text, mib: AI-AP-MIB::aiAPModelName}
        - {name: serial, oid: ".4", type: text, mib: AI-AP-MIB::aiAPSerialNum}
        - {name: cpu, oid: ".7", type: gauge, unit: "%", mib: AI-AP-MIB::aiAPCPUUtilization}
        - {name: mem_free, oid: ".8", type: gauge, hidden: true, mib: AI-AP-MIB::aiAPMemoryFree}
        - {name: mem_total, oid: ".10", type: gauge, hidden: true, mib: AI-AP-MIB::aiAPTotalMemory}
        - {name: memory, type: gauge, formula: (mem_total-mem_free)/mem_total*100, unit: "%"}
        - {name: uptime, oid: ".9", type: timeticks, mib: AI-AP-MIB::aiAPUptime}
        - {name: status, oid: ".11", type: enum, enum: {1: aktif, 2: mati}, mib: AI-AP-MIB::aiAPStatus}
    alerts:
      - {key: down, name: AP Instant mati, field: status, op: "==", value: mati, severity: critical, for_seconds: 300}

  - key: aruba.instant_radios
    name: Radio Aruba Instant
    version: 1
    kind: table
    interval: 300
    scope: {os: [aruba-instant]}
    definition:
      table: ".1.3.6.1.4.1.14823.2.3.3.1.2.2.1"
      label: radio_mac
      graph: [utilization, clients, noise]
      fields:
        - {name: ap_mac, type: mac, index: "1-6"}
        - {name: radio, type: gauge, index: "7"}
        - {name: radio_mac, oid: ".3", type: mac, mib: AI-AP-MIB::aiRadioMACAddress}
        - {name: channel, oid: ".4", type: text, mib: AI-AP-MIB::aiRadioChannel}
        - {name: noise_raw, oid: ".6", type: gauge, hidden: true, mib: AI-AP-MIB::aiRadioNoiseFloor}
        # Firmware differs on the sign; a noise floor is always below 0 dBm.
        - {name: noise, type: gauge, formula: -abs(noise_raw), unit: dBm}
        - {name: utilization, oid: ".8", type: gauge, unit: "%", mib: AI-AP-MIB::aiRadioUtilization64}
        - {name: clients, oid: ".21", type: gauge, mib: AI-AP-MIB::aiRadioClientNum}
        - {name: status, oid: ".20", type: enum, enum: {1: aktif, 2: mati}, mib: AI-AP-MIB::aiRadioStatus}
        - {name: mode, oid: ".22", type: text, mib: AI-AP-MIB::aiRadioMode}
    alerts:
      - {key: down, name: Radio Wi-Fi mati, field: status, op: "==", value: mati, severity: warning, for_seconds: 300}
      - {key: busy, name: Radio Wi-Fi sibuk, field: utilization, op: ">=", threshold: 80, severity: warning, for_seconds: 900}

  - key: aruba.instant_ssids
    name: SSID Aruba Instant
    version: 1
    kind: table
    interval: 300
    scope: {os: [aruba-instant]}
    definition:
      table: ".1.3.6.1.4.1.14823.2.3.3.1.1.7.1"
      label: ssid
      graph: [clients]
      fields:
        - {name: ssid, oid: ".2", type: text, mib: AI-AP-MIB::aiSSID}
        - {name: clients, oid: ".4", type: gauge, mib: AI-AP-MIB::aiSSIDClientNum}
        - {name: status, oid: ".3", type: enum, enum: {0: aktif, 1: dimatikan}, mib: AI-AP-MIB::aiSSIDStatus}
    alerts:
      - {key: disabled, name: SSID dimatikan, field: status, op: "==", value: dimatikan, severity: warning}
  ```

- [ ] **Step 4: Append the simulator rows to `testdata/snmprec/aruba.snmprec`**

  These rows sort after the file's last line (`…14823.2.2…`). The AP MACs are `00:0b:86:1a:b2:01` and `00:0b:86:1a:b2:02` (index `0.11.134.26.178.N`). Tag `64` is IpAddress.

  ```
  1.3.6.1.4.1.14823.2.3.3.1.1.7.1.2.1|4|GNC-Guest
  1.3.6.1.4.1.14823.2.3.3.1.1.7.1.2.2|4|GNC-Staff
  1.3.6.1.4.1.14823.2.3.3.1.1.7.1.3.1|2|0
  1.3.6.1.4.1.14823.2.3.3.1.1.7.1.3.2|2|1
  1.3.6.1.4.1.14823.2.3.3.1.1.7.1.4.1|2:numeric|function=sin,rate=0.01,scale=4,offset=14
  1.3.6.1.4.1.14823.2.3.3.1.1.7.1.4.2|2|0
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.2.0.11.134.26.178.1|4|AP-Lobby-1
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.2.0.11.134.26.178.2|4|AP-Lobby-2
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.3.0.11.134.26.178.1|64|10.20.0.11
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.3.0.11.134.26.178.2|64|10.20.0.12
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.4.0.11.134.26.178.1|4|CNKJK9P0AB
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.4.0.11.134.26.178.2|4|CNKJK9P0AC
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.6.0.11.134.26.178.1|4|515
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.6.0.11.134.26.178.2|4|515
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.7.0.11.134.26.178.1|2:numeric|function=sin,rate=0.01,scale=4,offset=12
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.7.0.11.134.26.178.2|2|0
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.8.0.11.134.26.178.1|2|512000000
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.8.0.11.134.26.178.2|2|480000000
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.9.0.11.134.26.178.1|67|25920000
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.9.0.11.134.26.178.2|67|0
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.10.0.11.134.26.178.1|2|1000000000
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.10.0.11.134.26.178.2|2|1000000000
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.11.0.11.134.26.178.1|2|1
  1.3.6.1.4.1.14823.2.3.3.1.2.1.1.11.0.11.134.26.178.2|2|2
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.3.0.11.134.26.178.1.0|4x|000b861ab210
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.3.0.11.134.26.178.1.1|4x|000b861ab220
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.3.0.11.134.26.178.2.0|4x|000b861ab230
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.4.0.11.134.26.178.1.0|4|36E
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.4.0.11.134.26.178.1.1|4|6
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.4.0.11.134.26.178.2.0|4|1
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.6.0.11.134.26.178.1.0|2|95
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.6.0.11.134.26.178.1.1|2|92
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.6.0.11.134.26.178.2.0|2|96
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.8.0.11.134.26.178.1.0|2:numeric|function=sin,rate=0.01,scale=10,offset=35
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.8.0.11.134.26.178.1.1|2:numeric|function=sin,rate=0.01,scale=5,offset=20
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.8.0.11.134.26.178.2.0|2|0
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.20.0.11.134.26.178.1.0|2|1
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.20.0.11.134.26.178.1.1|2|1
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.20.0.11.134.26.178.2.0|2|2
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.21.0.11.134.26.178.1.0|2:numeric|function=sin,rate=0.01,scale=3,offset=9
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.21.0.11.134.26.178.1.1|2|5
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.21.0.11.134.26.178.2.0|2|0
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.22.0.11.134.26.178.1.0|4|access
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.22.0.11.134.26.178.1.1|4|access
  1.3.6.1.4.1.14823.2.3.3.1.2.2.1.22.0.11.134.26.178.2.0|4|access
  ```

- [ ] **Step 5: Run the tests to verify they pass**

  Run: `cd /home/user/gnc-nms && go test ./internal/pollerpack/ 2>&1 | tail -3 && go test -tags integration ./internal/pollerpack/ ./internal/poller/ 2>&1 | tail -5`

  Expected: `ok` for each run. `TestSnmpsimPacks` covers the three Aruba pollers through `community()` → `aruba`.

- [ ] **Step 6: Commit**

  Paths: the three files above. Message: `feat: Aruba Instant poller pack`.

### Task 5: Smoke test, docs and end-to-end check

**Files:**
- Modify: `scripts/ui-smoke.mjs`
- Modify: `README.md`

**Interfaces:**
- Consumes: the simulated devices `ruijie-dist-01` and `aruba-ap-lobby` (seeded by `scripts/dev-seed.py`), the row labels from Tasks 3 and 4, and the scope summary text `OS …` from Task 2.

- [ ] **Step 1: Extend the smoke test**
  - Factor the existing "Tabel" wait loop (mikrotik-edge-01, `sfp-sfpplus1`/`sfp-sfpplus2`) into `async function waitForTables(host, texts)`. It reloads every 5 s for up to 150 s until `.ptables` contains every text, and throws `the Tabel tab of ${host} never showed ${texts.join(", ")}`.
  - Use it for MikroTik as before.
  - After the MikroTik port screenshot, open each of these hosts from the Perangkat list:

    | Host | Texts | Screenshot |
    |---|---|---|
    | `ruijie-dist-01` | `["TenGigabitEthernet 0/25", "TenGigabitEthernet 0/26"]` | `04c-ruijie-tables` |
    | `aruba-ap-lobby` | `["AP-Lobby-1", "AP-Lobby-2"]` | `04d-aruba-tables` |

  - On the Poller SNMP page, extend the `absent` list with `"Optik SFP Ruijie"` and `"AP Aruba Instant"`.

- [ ] **Step 2: Update `README.md`**
  - Pack bullet: after "Cisco (suhu, kipas, PSU, stack)", add "Ruijie (optik SFP, kipas, PSU, suhu), Aruba Instant (AP, radio, SSID)".
  - Roadmap line "Paket poller Ruijie dan Aruba, menyusul setelah desain singkat." becomes "Paket poller controller ArubaOS dan switch AOS-CX (sasaran OS untuk paket sudah ada)."

- [ ] **Step 3: Run the full suite**

  Run: `cd /home/user/gnc-nms && make test > /tmp/claude-0/s/787714025964/scratchpad/ra-make-test.log 2>&1; echo exit=$?; tail -15 /tmp/claude-0/s/787714025964/scratchpad/ra-make-test.log`

  Expected: `exit=0`, every Go package `ok` (unit and integration), web tests all pass, and no `postgres unavailable`.

- [ ] **Step 4: End-to-end on the dev stack**

  Run: `cd /home/user/gnc-nms && GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh start && grep "poller packs synced" .dev/logs/*.log | tail -1 && make smoke; bash scripts/dev-stack.sh stop`

  Expected:
  - the sync log line shows `created=7` on the existing dev database;
  - the smoke test ends `ok`, with screenshots `04c-ruijie-tables` and `04d-aruba-tables`.

  Look at both screenshots:
  - the Ruijie table shows port 0/26 without dBm values;
  - the Aruba table shows AP-Lobby-2 as `mati`.

- [ ] **Step 5: Commit**

  Paths: `scripts/ui-smoke.mjs README.md`. Message: `test: smoke covers Ruijie and Aruba packs; docs`.
