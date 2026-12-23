// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { id } from "../i18n/id.ts";
import { en } from "../i18n/en.ts";
import { ackThen, alertDescription, availabilityRows, eventLed, eventText, filterAlerts, groupEvents, mergeAlerts, needsAction, plainTitle, stripItems, worstDevices, worstTenants } from "./dashboardData.ts";

const translate = (dict) => (k, vars = {}) => (dict[k] ?? k).replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m));
const t = translate(id);

const alert = (id, over = {}) => ({
  id, device_id: id, severity: "warning", state: "firing", title: `Alert ${id}`, started_at: "2026-12-18T00:00:00Z",
  held_devices: [], held_hidden: 0, ...over,
});

const dashboard = (devices = {}, alerts = {}) => ({ devices, alerts, top_ports: [], busiest_ports: [], events: [] });

test("plainTitle drops the emoji that chat messages carry", () => {
  assert.equal(plainTitle("🔴 DOWN: core-01 (10.0.0.1)"), "DOWN: core-01 (10.0.0.1)");
  assert.equal(plainTitle("✅ PULIH: core-01"), "PULIH: core-01");
  assert.equal(plainTitle("🟠 CPU TINGGI: core-01"), "CPU TINGGI: core-01");
  assert.equal(plainTitle("CPU tinggi"), "CPU tinggi");
});

test("needsAction puts unacknowledged first, then by severity, then the oldest", () => {
  const rows = needsAction([
    alert(1, { state: "acknowledged", severity: "critical", started_at: "2026-12-01T00:00:00Z" }),
    alert(2, { severity: "info", started_at: "2026-12-02T00:00:00Z" }),
    alert(3, { severity: "warning", started_at: "2026-12-18T02:00:00Z" }),
    alert(4, { severity: "critical", started_at: "2026-12-18T03:00:00Z" }),
    alert(5, { severity: "warning", started_at: "2026-12-18T01:00:00Z" }),
    alert(6, { state: "acknowledged", severity: "warning" }),
    alert(7, { state: "resolved", severity: "critical" }),
  ], t);
  // an acknowledged critical (1) comes after an unacknowledged warning (5, 3)
  assert.deepEqual(rows.map((r) => r.alert.id), [4, 5, 3, 2, 1, 6]);
});

test("needsAction lists every open alert, with or without a device, described", () => {
  const rows = needsAction([
    alert(1, { kind: "device_down", target: "", title: "🔴 DOWN: core-01 (10.0.0.1)" }),
    alert(2, { device_id: 1 }),
    alert(3, { device_id: null }),
  ], t);
  assert.equal(rows.length, 3);
  assert.equal(rows[0].description, "Tidak menjawab ping maupun SNMP");
});

test("needsAction carries the root cause from held devices, in and out of scope", () => {
  const rows = needsAction([
    alert(1, { held_devices: [{ id: 8, hostname: "rtr-2" }], held_hidden: 0 }),
    alert(2, { held_devices: [], held_hidden: 12 }),
    alert(3),
  ], t);
  assert.deepEqual(rows.map((r) => r.rootCause), [{ held: ["rtr-2"], hidden: 0 }, { held: [], hidden: 12 }, null]);
});

test("alertDescription says in a sentence what each kind found, without the device and IP", () => {
  const d = (kind, target) => alertDescription(alert(1, { kind, target, title: "🟠 X: core-01 (10.0.0.1)" }), t);
  assert.equal(d("device_down", ""), "Tidak menjawab ping maupun SNMP");
  assert.equal(d("port_down", "ether1"), "Port ether1 down");
  assert.equal(d("cpu_high", ""), "CPU tinggi");
  assert.equal(d("mem_high", ""), "Memori tinggi");
  assert.equal(d("temp_high", "CPU board"), "Suhu tinggi: CPU board");
  assert.equal(d("if_util_high", "Gi1/0/48"), "Utilisasi tinggi di Gi1/0/48");
  assert.equal(d("if_errors", "Gi1/0/48"), "Error port tinggi di Gi1/0/48");
  assert.equal(d("icmp_loss", ""), "Packet loss tinggi");
  assert.equal(d("icmp_rtt_high", ""), "Latensi tinggi");
  assert.equal(d("poller_value", "Optik SFP sfp-sfpplus2"), "Nilai poller: Optik SFP sfp-sfpplus2");
  assert.equal(d("dhcp_pool_usage", "pool pool-tamu"), "Pool DHCP pool-tamu penuh");
  // a title without a target still reads as a sentence
  assert.equal(d("port_down", ""), "Port down");
  assert.equal(d("poller_value", ""), "Nilai poller melewati batas");
  assert.equal(d("dhcp_pool_usage", ""), "Pool DHCP penuh");
  assert.equal(alertDescription(alert(1, { kind: "port_down", target: "ether1" }), translate(en)), "Port ether1 is down");
});

test("alertDescription of an unknown kind drops the label, host and IP of the title", () => {
  const d = (title) => alertDescription(alert(1, { kind: "surprise", target: "", title }), t);
  assert.equal(d("🟠 BARU: core-01 (10.0.0.1) — kipas 2"), "kipas 2");
  assert.equal(d("CPU"), "CPU");
});

test("eventText turns the stored notification titles of the log into sentences", () => {
  const e = (kind, message) => eventText({ kind, message }, t);
  assert.equal(e("became_down", "Perangkat DOWN (tidak merespons ping maupun SNMP)"), "Perangkat down");
  // its own words: the alert that resolves at the same moment reads "Pulih"
  assert.equal(e("became_up", "Perangkat UP"), "Perangkat pulih");
  assert.equal(e("alert_resolved", "✅ PULIH: core-01 (10.0.0.1)"), "Pulih");
  assert.equal(e("alert_resolved", "✅ PULIH: core-01 (10.0.0.1) — ether1"), "Pulih: ether1");
  assert.equal(e("alert_fired", "🔴 DOWN: core-01 (10.0.0.1)"), "Tidak menjawab ping maupun SNMP");
  assert.equal(e("alert_fired", "🟠 NILAI POLLER: core-01 (10.0.0.1) — Optik SFP sfp1"), "Nilai poller: Optik SFP sfp1");
  assert.equal(e("alert_fired", "🟠 Pool DHCP penuh: core-01 (10.0.0.1) — pool tamu"), "Pool DHCP tamu penuh");
  assert.equal(e("alert_fired", "🟠 PORT DOWN: core-01 (10.0.0.1) — ether1"), "Port ether1 down");
  assert.equal(e("rebooted", "Perangkat reboot (sysUpTime ter-reset)"), "Perangkat reboot (sysUpTime ter-reset)");
  assert.equal(e("alert_fired", "sesuatu yang lain"), "sesuatu yang lain");
});

test("ackThen reloads after a refused acknowledgement too, and says whether it went through", async () => {
  const log = [];
  const run = (post) => ackThen(post, () => log.push("reload"), (e) => log.push(e.message));
  assert.equal(await run(async () => {}), true);
  assert.equal(await run(async () => { throw new Error("409"); }), false);
  assert.deepEqual(log, ["reload", "409", "reload"]);
});

test("filterAlerts puts each state in its own tab", () => {
  const all = [alert(1), alert(2, { state: "acknowledged" }), alert(3, { state: "resolved" }), alert(4)];
  const ids = (tab) => filterAlerts(all, tab, "").map((a) => a.id);
  assert.deepEqual(ids("active"), [1, 4]);
  assert.deepEqual(ids("acked"), [2]);
  assert.deepEqual(ids("resolved"), [3]);
});

test("filterAlerts searches title, device and customer, ignoring case and outer spaces", () => {
  const all = [
    alert(1, { title: "DOWN: core-01", device_name: "core-01", tenant_name: "PT Demo Nusantara" }),
    alert(2, { title: "CPU tinggi", device_name: "edge-02", tenant_name: "CV Contoh Jaya" }),
    alert(3, { title: "Pool DHCP penuh", device_name: null, tenant_name: "PT Demo Nusantara" }),
  ];
  const ids = (q) => filterAlerts(all, "active", q).map((a) => a.id);
  assert.deepEqual(ids("cpu TINGGI"), [2]);
  assert.deepEqual(ids("EDGE-02"), [2]);
  assert.deepEqual(ids("demo nusantara"), [1, 3]);
  assert.deepEqual(ids("  core  "), [1]);
  assert.deepEqual(ids("   "), [1, 2, 3]);
  assert.deepEqual(ids("tidak ada"), []);
  // what the row shows can be searched for too
  const down = [alert(9, { kind: "device_down", target: "", title: "DOWN: core-09" })];
  assert.equal(filterAlerts(down, "active", "menjawab ping", t).length, 1);
});

test("mergeAlerts keeps one copy per id, the resolved one, newest first", () => {
  const at = (day) => `2026-12-${day}T00:00:00Z`;
  const open = [alert(3, { started_at: at("03") }), alert(2, { started_at: at("02") }), alert(1, { started_at: at("01") })];
  // 2 resolved between the two requests
  const resolved = [alert(4, { state: "resolved", started_at: at("04") }), alert(2, { state: "resolved", started_at: at("02") })];
  assert.deepEqual(mergeAlerts(open, resolved).map((a) => [a.id, a.state]), [
    [4, "resolved"],
    [3, "firing"],
    [2, "resolved"],
    [1, "firing"],
  ]);
});

test("stripItems gives the five 2a segments, each linking to its filtered list", () => {
  const items = stripItems(dashboard({ down: 1, unreachable: 1, warning: 2, up: 40 }, { critical: 1, warning: 2 }), [
    alert(1),
    alert(2),
    alert(3, { state: "acknowledged" }),
  ]);
  assert.deepEqual(items.map((i) => [id[i.label], i.value, i.href]), [
    ["Down", 1, "/devices?status=down"],
    ["Tak terjangkau", 1, "/devices?status=unreachable"],
    ["Peringatan", 2, "/devices?status=warning"],
    ["Up", 40, "/devices?status=up"],
    ["Alert aktif", 3, "/alerts"],
  ]);
});

test("stripItems notes that unreachable devices are held and how many alerts are acknowledged", () => {
  const items = stripItems(dashboard({ unreachable: 1 }, { warning: 2 }), [alert(1), alert(2, { state: "acknowledged" })]);
  const unreachable = items.find((i) => i.key === "unreachable");
  assert.equal(unreachable.note.key, "dash.strip.heldNote");
  assert.equal(id[unreachable.note.key], "ditahan, induknya down");
  const active = items.find((i) => i.key === "alerts");
  assert.equal(id[active.note.key], "{acked} sudah diakui");
  assert.deepEqual(active.note.vars, { acked: 1 });
});

test("stripItems shows zeros without a note that would claim something", () => {
  const items = stripItems(dashboard(), []);
  assert.deepEqual(items.map((i) => i.value), [0, 0, 0, 0, 0]);
  // no unreachable device: the segment counts devices like its neighbours
  assert.equal(items.find((i) => i.key === "unreachable").note.key, "dash.strip.devices");
  assert.equal(items.find((i) => i.key === "alerts").note, undefined);
});

test("stripItems says nothing about acknowledged alerts when the alerts could not be loaded", () => {
  const items = stripItems(dashboard({}, { warning: 2 }), undefined);
  assert.equal(items.find((i) => i.key === "alerts").value, 2);
  assert.equal(items.find((i) => i.key === "alerts").note, undefined);
});

test("groupEvents folds identical events from the same moment into one line", () => {
  const ev = (id, name, message, at, kind = "status") => ({ id, device_id: id, device_name: name, kind, message, created_at: at });
  const groups = groupEvents([
    ev(1, "cisco", "Perangkat reboot", "2026-12-18T06:49:10Z"),
    ev(2, "ruijie", "Perangkat reboot", "2026-12-18T06:49:05Z"),
    ev(3, "aruba", "Perangkat reboot", "2026-12-18T06:48:40Z"),
    ev(4, "cisco", "Down", "2026-12-18T06:40:00Z"),
    ev(5, "mikrotik", "Perangkat reboot", "2026-12-18T05:00:00Z"),
  ]);
  assert.deepEqual(groups.map((g) => [g.message, g.devices.map((d) => d.name)]), [
    ["Perangkat reboot", ["cisco", "ruijie", "aruba"]],
    ["Down", ["cisco"]],
    ["Perangkat reboot", ["mikrotik"]],
  ]);
  assert.equal(groups[0].at, "2026-12-18T06:49:10Z");
});

test("eventLed shows the state an event moved the device into", () => {
  assert.equal(eventLed("became_down"), "down");
  assert.equal(eventLed("unreachable"), "unreachable");
  assert.equal(eventLed("became_warning"), "warning");
  assert.equal(eventLed("flapping_start"), "flapping");
  assert.equal(eventLed("became_up"), "up");
  assert.equal(eventLed("flapping_end"), "up");
  assert.equal(eventLed("alert_resolved"), "up");
  assert.equal(eventLed("notify_failed"), "warning");
  assert.equal(eventLed("rebooted"), "unknown");
  assert.equal(eventLed("something_new"), "unknown");
});

const availability = (over) => ({ ...dashboard({ up: 1 }), availability: { month: "2026-12", achieved: 99.96, target: 99.5, below: 0, ...over } });
const note = (item) => item.note && t(item.note.key, item.note.vars);

test("stripItems adds the month's availability with the single customer's target", () => {
  const items = stripItems(availability(), []);
  assert.equal(items.length, 6);
  const last = items[5];
  assert.equal(t(last.label, last.labelVars), "Ketersediaan Desember");
  assert.equal(last.value, "99,96%");
  assert.equal(note(last), "target 99,5%");
  assert.equal(last.href, "/reports?tab=availability");
  assert.equal(translate(en)(last.label, stripItems(availability(), [], "en")[5].labelVars), "Availability December");
});

test("stripItems counts the customers below target when there are several", () => {
  assert.equal(note(stripItems(availability({ target: null, below: 2 }), [])[5]), "2 pelanggan di bawah target");
});

test("stripItems never shows a figure for a month without data, nor rounds up to the target", () => {
  const none = stripItems(availability({ achieved: null, target: null }), [])[5];
  assert.equal(none.value, "—");
  assert.equal(none.note, undefined);
  assert.equal(stripItems(availability({ achieved: 99.499999 }), [])[5].value, "99,49%");
});

test("stripItems flags a single customer below target", () => {
  assert.deepEqual(stripItems(availability({ achieved: 99.2 }), [])[5].below, { achieved: 99.2, target: 99.5 });
  // Rounding must not hide it: the value stays under the target.
  assert.equal(stripItems(availability({ achieved: 99.499999 }), [])[5].below.target, 99.5);
  // On target, several customers, or no data: nothing to flag.
  for (const over of [{ achieved: 99.5 }, { achieved: 99.96 }, { achieved: 90, target: null, below: 1 }, { achieved: null }]) {
    assert.equal(stripItems(availability(over), [])[5].below, undefined, JSON.stringify(over));
  }
});

test("the verdict under an achieved figure is true at exactly the target", () => {
  assert.equal(id["dash.avail.met"], "memenuhi target");
  assert.equal(en["dash.avail.met"], "meets target");
  assert.equal(id["rep.belowTarget"], "di bawah target");
});

const month = (name, achieved) => ({ name, achieved });

test("worstTenants lists the lowest first, no data last, ties in input order, four by default", () => {
  const list = [month("a", null), month("b", 100), month("c", 98), month("d", 99), month("e", 98), month("f", null)];
  assert.deepEqual(worstTenants(list).map((x) => x.name), ["c", "e", "d", "b"]);
  assert.deepEqual(worstTenants(list, list.length).map((x) => x.name), ["c", "e", "d", "b", "a", "f"]);
  assert.equal(list[0].name, "a");
});

test("worstDevices orders devices the same way", () => {
  const list = [month("a", null), month("b", 100), month("c", 0), month("d", 0), month("e", 50)];
  assert.deepEqual(worstDevices(list).map((x) => x.name), ["c", "d", "e", "b"]);
  assert.deepEqual(worstDevices(list, 2).map((x) => x.name), ["c", "d"]);
});

const figures = (over) => ({ days: [], achieved: 99.9, outage_s: 0, down_s: 0, unreach_s: 0, ...over });

test("availabilityRows gives a customer's outage as the time any device was out", () => {
  const rows = availabilityRows({
    tenants: [
      figures({ tenant_id: 1, name: "A", target: 99.5, achieved: 99.5, outage_s: 480, down_s: 700, unreach_s: 100 }),
      figures({ tenant_id: 2, name: "B", target: 99.5, achieved: 99.27, outage_s: 60 }),
      figures({ tenant_id: 3, name: "C", target: 99, achieved: null }),
    ],
  });
  assert.deepEqual(
    rows.map((r) => [r.name, r.outage, r.below, r.target, r.to]),
    [
      ["B", 60, true, 99.5, "/reports?tab=availability&tenant=2"],
      // At the target is not below it.
      ["A", 480, false, 99.5, "/reports?tab=availability&tenant=1"],
      // Nothing monitored: no outage figure and no verdict.
      ["C", null, null, 99, "/reports?tab=availability&tenant=3"],
    ],
  );
});

test("availabilityRows gives a device's outage as down plus unreachable, against the customer's target", () => {
  const rows = availabilityRows({
    tenant: { target: 99.9 },
    devices: [
      figures({ device_id: 4, hostname: "core", achieved: 99.95, down_s: 120, unreach_s: 60 }),
      figures({ device_id: null, hostname: "gone", achieved: 50, down_s: 10 }),
    ],
  });
  assert.deepEqual(
    rows.map((r) => [r.name, r.outage, r.below, r.target, r.to]),
    [
      ["gone", 10, true, 99.9, null],
      ["core", 180, false, 99.9, "/devices/4"],
    ],
  );
});
