// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { id } from "../i18n/id.ts";
import { reasonText, statusSeconds } from "./deviceStatus.ts";

const t = (k, v = {}) => (id[k] ?? k).replace(/\{(\w+)\}/g, (m, n) => v[n] ?? m);

test("a parent outside the viewer's scope is never named", () => {
  const d = { status_reason: "parent_down", parent_outside_scope: true };
  assert.equal(reasonText(d, t), "Induk di luar cakupan Anda sedang down");
  assert.equal(reasonText({ ...d, parent_outside_scope: false }, t), "Perangkat induk down");
});

test("staff, who may see the other customer, are not told it is outside their scope", () => {
  const d = { status_reason: "parent_down", parent_outside_scope: true };
  assert.equal(reasonText(d, t, { parent: "core-01" }), "Induk core-01 di pelanggan lain sedang down");
  assert.equal(reasonText(d, t, {}), "Induk di pelanggan lain sedang down");
  // a parent of the same customer, or another reason, reads as for anyone
  assert.equal(reasonText({ ...d, parent_outside_scope: false }, t, {}), "Perangkat induk down");
  assert.equal(reasonText({ status_reason: "icmp_failed", parent_outside_scope: true }, t, {}), "Ping gagal, SNMP menjawab");
});

test("other reasons read the same either way, and an unknown or missing one reads empty", () => {
  assert.equal(reasonText({ status_reason: "icmp_failed", parent_outside_scope: true }, t), "Ping gagal, SNMP menjawab");
  assert.equal(reasonText({ status_reason: "surprise" }, t), "");
  assert.equal(reasonText({ status_reason: "" }, t), "");
});

const now = Date.parse("2026-12-23T10:00:00Z");
const ev = (kind, ago) => ({ kind, created_at: new Date(now - ago * 1000).toISOString() });

test("the time in a status comes from the event that began it, else the uptime of an up device", () => {
  assert.equal(statusSeconds({ status: "down", uptime_s: 999 }, [ev("alert_fired", 10), ev("became_down", 300), ev("became_up", 900)], now), 300);
  assert.equal(statusSeconds({ status: "up", uptime_s: 5000 }, [ev("rebooted", 100), ev("became_up", 200)], now), 200);
  assert.equal(statusSeconds({ status: "up", uptime_s: 5000 }, [ev("rebooted", 100)], now), 5000);
  assert.equal(statusSeconds({ status: "unreachable", uptime_s: 5 }, [ev("unreachable", 60)], now), 60);
  // A newer status event of another kind means the log does not say when this one began.
  assert.equal(statusSeconds({ status: "down", uptime_s: 5 }, [ev("became_up", 60), ev("became_down", 600)], now), null);
  assert.equal(statusSeconds({ status: "unknown", uptime_s: 0 }, [], now), null);
});
