// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { eventLed, groupEvents, needsAction, plainTitle, rackSites } from "./dashboardData.ts";

const dev = (id, hostname, over = {}) => ({
  id, hostname, ip: `10.0.0.${id}`, tenant_id: 1, tenant_name: "PT Demo", location: "POP Bekasi",
  status: "up", status_reason: "", disabled: false, last_polled_at: "2026-12-18T00:00:00Z", ...over,
});

test("plainTitle drops the emoji that chat messages carry", () => {
  assert.equal(plainTitle("🔴 DOWN: core-01 (10.0.0.1)"), "DOWN: core-01 (10.0.0.1)");
  assert.equal(plainTitle("✅ PULIH: core-01"), "PULIH: core-01");
  assert.equal(plainTitle("🟠 CPU TINGGI: core-01"), "CPU TINGGI: core-01");
  assert.equal(plainTitle("CPU tinggi"), "CPU tinggi");
});

test("rackSites groups ports per tenant and location, in fixed hostname order", () => {
  const sites = rackSites([
    dev(3, "switch-10", { status: "down" }),
    dev(1, "switch-2"),
    dev(2, "router-1", { location: "POP Cikarang" }),
    dev(4, "ap-1", { tenant_id: 2, tenant_name: "CV Contoh", location: "" }),
  ]);
  assert.deepEqual(sites.map((s) => [s.tenantName, s.location, s.ports.map((p) => p.hostname)]), [
    ["CV Contoh", "", ["ap-1"]],
    ["PT Demo", "POP Bekasi", ["switch-2", "switch-10"]],
    ["PT Demo", "POP Cikarang", ["router-1"]],
  ]);
  // status never reorders ports, so a device keeps its place in the rack
  assert.equal(sites[1].ports[1].status, "down");
  assert.deepEqual([sites[1].up, sites[1].total], [1, 2]);
});

test("rackSites counts disabled devices as ports but not as monitored", () => {
  const [site] = rackSites([dev(1, "a"), dev(2, "b", { disabled: true, status: "unknown" })]);
  assert.deepEqual([site.up, site.total, site.ports.length], [1, 1, 2]);
});

test("needsAction lists each device once, merging its open alert", () => {
  const devices = [dev(1, "core-01", { status: "down" }), dev(2, "edge-01"), dev(3, "ap-01", { status: "unreachable" })];
  const alerts = [
    { id: 9, device_id: 1, severity: "critical", title: "🔴 DOWN: core-01 (10.0.0.1)", started_at: "2026-12-18T00:00:00Z", state: "firing" },
    { id: 8, device_id: 2, severity: "warning", title: "🟠 CPU TINGGI: edge-01 (10.0.0.2)", started_at: "2026-12-18T01:00:00Z", state: "firing" },
  ];
  const rows = needsAction(alerts, devices);
  assert.deepEqual(rows.map((r) => [r.device?.hostname, r.alert?.id ?? null]), [
    ["core-01", 9],
    ["ap-01", null],
    ["edge-01", 8],
  ]);
  assert.equal(rows[0].title, "DOWN: core-01 (10.0.0.1)");
});

test("needsAction keeps alerts without a device and skips disabled devices", () => {
  const rows = needsAction(
    [{ id: 5, device_id: null, severity: "info", title: "Uji", started_at: "2026-12-18T00:00:00Z", state: "firing" }],
    [dev(1, "x", { status: "down", disabled: true })],
  );
  assert.deepEqual(rows.map((r) => [r.device, r.alert.id]), [[null, 5]]);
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
