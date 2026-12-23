// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { marks, yRange } from "./chartMarks.ts";

const at = (s) => new Date(s * 1000).toISOString();
const from = 1_000_000, to = from + 86400;
const event = (kind, ts) => ({ id: ts, kind, message: kind, created_at: at(ts) });
const alert = (over = {}) => ({ id: 1, port_id: null, state: "resolved", started_at: at(from + 100), resolved_at: at(from + 200), ...over });
const run = (over = {}, events = [], alerts = [], thresholds = {}) => marks(events, alerts, thresholds, { kind: "traffic", from, to, ...over });

test("a reboot inside the window gives one line labelled Reboot", () => {
  const m = run({}, [event("rebooted", from + 60), event("rebooted", from - 60), event("alert_fired", from + 70)]);
  assert.deepEqual(m.lines, [{ ts: from + 60, label: "Reboot" }]);
});

test("became down and up are lines, oldest first", () => {
  const m = run({}, [event("became_up", from + 500), event("became_down", from + 400)]);
  assert.deepEqual(m.lines.map((l) => l.label), ["Down", "Up"]);
});

test("a port alert counts only on its own port's charts, a device alert on every chart", () => {
  const port = alert({ port_id: 7 });
  assert.equal(run({ ifIndex: 2, portId: 7 }, [], [port]).bands.length, 1);
  assert.equal(run({ ifIndex: 3, portId: 8 }, [], [port]).bands.length, 0);
  assert.equal(run({ kind: "cpu" }, [], [port]).bands.length, 0);
  assert.equal(run({ ifIndex: 3, portId: 8 }, [], [alert()]).bands.length, 1);
});

test("bands are the part of an alert inside the window; an open alert runs to its end", () => {
  const m = run({}, [], [
    alert({ started_at: at(from - 500), resolved_at: at(from + 50) }),
    alert({ started_at: at(to - 100), resolved_at: null, state: "firing" }),
    alert({ started_at: at(from - 500), resolved_at: at(from - 400) }),
  ]);
  assert.deepEqual(m.bands, [{ from, to: from + 50 }, { from: to - 100, to }]);
});

test("a utilisation threshold of 90 on a 1 Gbps port is 9e8 bits/s", () => {
  const m = run({ ifIndex: 1, speedBps: 1e9 }, [], [], { if_util_high: 90, cpu_high: 50 });
  assert.deepEqual(m.threshold, { value: 9e8, label: "Ambang alert 90%" });
});

test("cpu, memory and temperature take their own rule", () => {
  const th = { cpu_high: 85, mem_high: 95, temp_high: 70 };
  assert.deepEqual(run({ kind: "cpu" }, [], [], th).threshold, { value: 85, label: "Ambang alert 85%" });
  assert.deepEqual(run({ kind: "memory" }, [], [], th).threshold, { value: 95, label: "Ambang alert 95%" });
  assert.deepEqual(run({ kind: "temperature" }, [], [], th).threshold, { value: 70, label: "Ambang alert 70 °C" });
  assert.equal(run({ kind: "temperature", thresholdText: "Alert threshold" }, [], [], th).threshold.label, "Alert threshold 70 °C");
});

test("no rule, another chart or a port of unknown speed gives no threshold", () => {
  assert.equal(run({ speedBps: 1e9 }).threshold, undefined);
  assert.equal(run({ kind: "rtt" }, [], [], { cpu_high: 90 }).threshold, undefined);
  assert.equal(run({ ifIndex: 1, speedBps: 0 }, [], [], { if_util_high: 90 }).threshold, undefined);
  assert.equal(run({ kind: "errors", speedBps: 1e9 }, [], [], { if_util_high: 90 }).threshold, undefined);
});

test("a threshold far above the data stays off the scale", () => {
  const [lo, hi] = yRange(0, 4.5e6, 9e8);
  assert.equal(lo, 0);
  assert.ok(Math.abs(hi - 4.95e6) < 1, `${hi}`);
  assert.deepEqual(yRange(null, null, 9e8), [0, 1]);
});

test("a threshold within four times the data is on the scale", () => {
  assert.ok(Math.abs(yRange(0, 3e8, 9e8)[1] - 9.9e8) < 1);
  assert.ok(Math.abs(yRange(0, 2.25e8, 9e8)[1] - 9.9e8) < 1, "a quarter of the threshold counts");
  assert.ok(Math.abs(yRange(0, 100, undefined)[1] - 110) < 1e-9);
  assert.ok(Math.abs(yRange(0, 100, 90)[1] - 110) < 1e-9);
});
