// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { LIMITS, emptyDraft, emptyField, fieldError, fromPoller, hideField, metricItems, pollerAccess, pollerSource, prefillDraft, ruleCondition, ruleFields, ruleOps, scopeSummary, templateCondition, thresholdDefault, toPayload } from "./pollerData.ts";
import { id } from "../i18n/id.ts";

const t = (k, vars) => {
  const s = id[k] ?? k;
  return vars ? s.replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m)) : s;
};

test("a new table poller starts at 300 s and 2000 rows, a scalar at 60 s", () => {
  const d = emptyDraft("table");
  assert.equal(d.interval_seconds, 300);
  assert.equal(d.max_rows, 2000);
  assert.equal(d.fields.length, 1);
  assert.equal(emptyDraft("scalar").interval_seconds, 60);
});

test("the payload trims names and drops empty enum maps", () => {
  const d = emptyDraft("table");
  d.name = "  Optik SFP ";
  d.key = " demo.optical ";
  d.table = " .1.3.6.1.4.1.14988.1.1.19.1.1 ";
  d.fields = [
    { ...emptyField(), name: " name ", oid: " .2 ", type: "text" },
    { ...emptyField(), name: "status", oid: ".3", type: "enum", enumText: "  \n " },
    { ...emptyField(), name: "oper", oid: ".4", type: "enum", enumText: "2 = down\n1 = up" },
  ];
  const p = toPayload(d);
  assert.equal(p.name, "Optik SFP");
  assert.equal(p.key, "demo.optical");
  assert.equal(p.definition.table, ".1.3.6.1.4.1.14988.1.1.19.1.1");
  assert.equal(p.definition.fields[0].name, "name");
  assert.equal(p.definition.fields[0].oid, ".2");
  assert.ok(!("enum" in p.definition.fields[1]));
  assert.deepEqual(p.definition.fields[2].enum, { 1: "up", 2: "down" });
  assert.ok(!("scope" in p) || Object.keys(p.scope).length === 0);
});

test("a formula field sends no OID and a scalar sends no table settings", () => {
  const d = emptyDraft("scalar");
  d.fields = [{ ...emptyField(), name: "x", oid: ".1.3.6.1.2.1.1.3.0", formula: "y*2" }];
  const p = toPayload(d);
  assert.ok(!("oid" in p.definition.fields[0]));
  assert.ok(!("table" in p.definition) && !("max_rows" in p.definition) && !("label" in p.definition));
});

test("fromPoller(toPayload(draft)) gives the draft back", () => {
  const d = {
    ...emptyDraft("table"),
    key: "demo.optical", name: "Optik SFP", table: ".1.3.6.1.4.1.14988.1.1.19.1.1", label: "name", count: true,
    max_rows: 500, interval_seconds: 120, enabled: true,
    fields: [
      { ...emptyField(), name: "name", oid: ".2", type: "text", mib: "MIKROTIK-MIB::mtxrOpticalName" },
      { ...emptyField(), name: "rx", oid: ".10", type: "gauge", hidden: true },
      { ...emptyField(), name: "rx_dbm", type: "gauge", formula: "rx/1000", unit: "dBm", graph: true },
      { ...emptyField(), name: "oper", oid: ".4", type: "enum", enumText: "1 = up\n2 = down" },
    ],
    scope: { all: false, vendors: "MikroTik", models: "CCR2004*, RB5009*", os: "aruba-instant, rgos", tags: "hotspot", device_ids: [3, 9], exclude_tenants: [7] },
  };
  const back = fromPoller({ id: 4, builtin: false, pack_version: 0, ...toPayload(d) });
  assert.deepEqual(back, d);
});

test("fieldError finds a field's message by its path", () => {
  const errs = { "definition.fields[1].formula": "rumus tidak lengkap", name: "nama wajib diisi" };
  assert.equal(fieldError(errs, "definition.fields[1].formula"), "rumus tidak lengkap");
  assert.equal(fieldError(errs, "definition.fields[0].formula"), undefined);
  assert.equal(fieldError(undefined, "name"), undefined);
});

test("the payload carries os only when set", () => {
  const d = emptyDraft("table");
  assert.deepEqual(toPayload({ ...d, scope: { ...d.scope, os: " rgos , aruba-instant " } }).scope.os, ["rgos", "aruba-instant"]);
  assert.equal("os" in toPayload(emptyDraft("table")).scope, false);
});

test("scopeSummary says where a poller runs", () => {
  assert.equal(scopeSummary({ os: ["rgos"] }, t), "OS rgos");
  assert.equal(scopeSummary({ vendors: ["MikroTik"] }, t), "Semua MikroTik");
  assert.equal(scopeSummary({ device_ids: [1, 2, 3] }, t), "3 perangkat");
  assert.equal(scopeSummary({}, t), "Belum dipasang");
  assert.equal(scopeSummary({ all: true }, t), "Semua perangkat");
  assert.equal(scopeSummary({ tags: ["hotspot"] }, t), "Tag hotspot");
  assert.equal(scopeSummary({ vendors: ["MikroTik"], exclude_tenants: [7] }, t), "Semua MikroTik, kecuali 1 pelanggan");
});

test("metricItems lists built-in graphs first, then poller fields and row counts", () => {
  const pollers = [
    {
      key: "demo.optical", name: "Optik SFP", kind: "table", label: "name", count: true,
      fields: [
        { name: "name", type: "text", unit: "", graph: false },
        { name: "rx_dbm", type: "gauge", unit: "dBm", graph: true },
        { name: "rx_bytes", type: "counter", unit: "B", graph: true },
        { name: "temp", type: "gauge", unit: "C", graph: false },
      ],
    },
    { key: "demo.leases", name: "Lease DHCP", kind: "scalar", label: "", count: false, fields: [{ name: "leases", type: "gauge", unit: "", graph: true }] },
  ];
  const items = metricItems(["cpu", "rtt"], pollers, t);
  assert.deepEqual(items.map((x) => x.label), ["CPU", "Latensi ping", "Optik SFP: rx_dbm", "Optik SFP: rx_bytes", "Optik SFP: jumlah baris", "Lease DHCP: leases"]);
  assert.deepEqual(items[0].params, { kind: "cpu" });
  assert.deepEqual(items[2].params, { kind: "poller", poller: "demo.optical", field: "rx_dbm" });
  assert.equal(items[2].unit, "dBm");
  assert.deepEqual(items[3].params, { kind: "poller_counter", poller: "demo.optical", field: "rx_bytes" });
  assert.equal(items[3].unit, "B/s");
  assert.deepEqual(items[4].params, { kind: "poller_rows", poller: "demo.optical" });
  assert.equal(new Set(items.map((x) => x.id)).size, items.length);
});

test("prefillDraft turns a walked OID into a single-value poller", () => {
  const d = prefillDraft(".1.3.6.1.4.1.14988.1.1.6.1.0", "mtxrDHCPLeaseCount.0");
  assert.equal(d.kind, "scalar");
  assert.equal(d.interval_seconds, 60);
  assert.equal(d.fields[0].oid, ".1.3.6.1.4.1.14988.1.1.6.1.0");
  assert.equal(d.fields[0].name, "mtxrdhcpleasecount");
  assert.equal(prefillDraft(".1.3.6.1.2.1.1.3.0", "").fields[0].name, "");
  assert.equal(prefillDraft(".1.3.6.1.2.1.2.2.1.2.3", "IF-MIB::ifDescr.3").fields[0].name, "ifdescr");
  // A name that is only a distant ancestor (vendor MIB not loaded) says nothing about the value.
  const far = prefillDraft(".1.3.6.1.4.1.14988.1.1.6.1.0", "SNMPv2-SMI::enterprises.14988.1.1.6.1.0");
  assert.equal(far.fields[0].name, "");
  assert.equal(far.fields[0].mib, "");
});

test("poller_value rules offer graph and enum fields, enum fields only with == and !=", () => {
  const p = {
    key: "demo.optical", name: "Optik SFP", kind: "table", label: "name", count: false,
    fields: [
      { name: "name", type: "text", unit: "", graph: false },
      { name: "rx_dbm", type: "gauge", unit: "dBm", graph: true },
      { name: "temp", type: "gauge", unit: "C", graph: false },
      { name: "status", type: "enum", unit: "", graph: false, enum_labels: ["up", "down"] },
    ],
  };
  assert.deepEqual(ruleFields(p).map((f) => f.name), ["rx_dbm", "status"]);
  assert.deepEqual(ruleOps(p.fields[3]), ["==", "!="]);
  assert.deepEqual(ruleOps(p.fields[1]), [">", "<", ">=", "<=", "==", "!="]);
  assert.deepEqual(ruleOps(undefined), [">", "<", ">=", "<=", "==", "!="]);
});

test("ruleCondition shows a poller_value rule as field, operator and value", () => {
  assert.equal(ruleCondition({ threshold: -25, for_seconds: 0, poller: "demo.optical", field: "rx_dbm", op: "<" }), "rx_dbm < -25");
  assert.equal(ruleCondition({ threshold: 0, for_seconds: 0, poller: "demo.optical", field: "status", op: "!=", value: "up" }), "status != up");
});

test("hiding a field stops its graph and frees the row label", () => {
  const d = emptyDraft("table");
  d.fields = [
    { ...emptyField(), name: "name", oid: ".2", type: "text" },
    { ...emptyField(), name: "rx", oid: ".10", type: "gauge", graph: true },
  ];
  d.label = "name";
  const a = hideField(d, 1, true);
  assert.equal(a.fields[1].hidden, true);
  assert.equal(a.fields[1].graph, false);
  assert.equal(a.label, "name");
  const b = hideField(a, 0, true);
  assert.equal(b.label, "");
  assert.equal(d.fields[1].graph, true, "the draft passed in is not changed");
  assert.equal(hideField(b, 1, false).fields[1].hidden, false);
});

test("the form limits are the server's", () => {
  const go = readFileSync(new URL("../../../internal/custompoll/definition.go", import.meta.url), "utf8");
  const val = (name) => Number(go.match(new RegExp(`\\b${name}\\s*=\\s*(\\d+)`))[1]);
  assert.deepEqual(LIMITS, { intervalMin: val("MinInterval"), intervalMax: val("MaxInterval"), maxRows: val("MaxRowsLimit") });
});

test("a single-value poller's source is its MIB object name, else its OID", () => {
  const scalar = (fields) => ({ kind: "scalar", definition: { fields } });
  const leases = { name: "leases", type: "gauge", oid: ".1.3.6.1.4.1.14988.1.1.6.1.0", mib: "MIKROTIK-MIB::mtxrDHCPLeaseCount" };
  assert.deepEqual(pollerSource(scalar([leases]), t), { text: "MIKROTIK-MIB::mtxrDHCPLeaseCount", mono: true });
  const mixed = [
    { name: "up", type: "timeticks", oid: ".1.3.6.1.2.1.1.3.0" },
    { name: "up_s", type: "seconds", formula: "up/100" },
    { name: "svc", type: "gauge", oid: ".1.3.6.1.2.1.1.7.0", mib: "SNMPv2-MIB::sysServices" },
  ];
  assert.deepEqual(pollerSource(scalar(mixed), t), { text: ".1.3.6.1.2.1.1.3.0 +1", mono: true });
  assert.deepEqual(pollerSource({ kind: "table", definition: { fields: [leases, leases, leases] } }, t), { text: "tabel, 3 kolom", mono: false });
});

test("a poller the caller cannot change offers only viewing and copying", () => {
  assert.deepEqual(pollerAccess({ builtin: false, editable: true }), { edit: true, toggle: true, remove: true, locked: null });
  assert.deepEqual(pollerAccess({ builtin: false }), { edit: true, toggle: true, remove: true, locked: null });
  assert.deepEqual(pollerAccess({ builtin: true, editable: true }), { edit: false, toggle: true, remove: false, locked: "builtin" });
  assert.deepEqual(pollerAccess({ builtin: true, editable: false }), { edit: false, toggle: false, remove: false, locked: "builtin" });
  assert.deepEqual(pollerAccess({ builtin: false, editable: false }), { edit: false, toggle: false, remove: false, locked: "scope" });
});

test("a single-value poller's graph is named after its field, a row count after its rows", () => {
  const pollers = [
    { key: "demo.optical", name: "Optik SFP", kind: "table", label: "name", count: true, fields: [{ name: "rx_dbm", type: "gauge", unit: "dBm", graph: true }] },
    { key: "demo.leases", name: "Lease DHCP", kind: "scalar", label: "", count: false, fields: [{ name: "leases", type: "gauge", unit: "", graph: true }] },
  ];
  const items = metricItems([], pollers, t);
  assert.deepEqual(items.map((x) => x.series), [undefined, "jumlah baris", "leases"]);
});

test("emptyField starts with no index", () => {
  assert.equal(emptyField().index, "");
});

test("index fields survive fromPoller and toPayload", () => {
  const d = fromPoller({
    kind: "table", name: "Klien wireless", key: "w.c",
    definition: { table: ".1.3.6.1.4.1.14988.1.1.1.2.1", fields: [
      { name: "mac", type: "mac", index: "1-6" },
      { name: "signal", type: "gauge", oid: ".3" },
    ] },
  });
  assert.equal(d.fields[0].index, "1-6");
  assert.equal(d.fields[0].oid, "");
  const p = toPayload(d);
  assert.equal(p.definition.fields[0].index, "1-6");
  assert.ok(!("oid" in p.definition.fields[0]));
  assert.ok(!("index" in p.definition.fields[1]));
});

test("templateCondition adds how long the condition must hold", () => {
  const tpl = (params) => ({ key: "k", name: "n", poller: "p", poller_name: "P", severity: "warning", enabled: false, params });
  assert.equal(templateCondition(tpl({ field: "status", op: "==", value: "down", threshold: 0, for_seconds: 120 })), "status == down, selama 120 detik");
  assert.equal(templateCondition(tpl({ field: "rx_dbm", op: "<", threshold: -25, for_seconds: 0 })), "rx_dbm < -25");
});

test("a scalar keeps its OID when a field still carries an index from table mode", () => {
  const d = emptyDraft("table");
  d.fields = [{ ...emptyField(), name: "uptime", type: "gauge", index: "1" }];
  d.kind = "scalar"; // the index input is hidden for scalars
  d.fields[0].oid = ".1.3.6.1.2.1.1.3.0";
  const f = toPayload(d).definition.fields[0];
  assert.equal(f.oid, ".1.3.6.1.2.1.1.3.0");
  assert.ok(!("index" in f));
});

test("choosing the DHCP pool kind starts the threshold at 90", () => {
  assert.equal(thresholdDefault("dhcp_pool_usage", 80), 90);
  assert.equal(thresholdDefault("cpu_high", 80), 80);
});
