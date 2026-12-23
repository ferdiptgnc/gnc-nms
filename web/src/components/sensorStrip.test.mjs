// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { sensorTiles, sparkPoints } from "./sensorStrip.ts";

const sensor = (kind, value) => ({ kind, value, unit: "" });
const device = (over = {}) => ({ status: "up", last_polled_at: "2026-12-23T00:00:00Z", icmp_rtt_ms: 3.14, icmp_loss: 0, ...over });
const port = (i, over = {}) => ({ id: i, if_index: i, name: `Gi1/0/${i}`, descr: "", type: 6, admin_status: 1, oper_status: 1, ...over });
const byId = (tiles) => Object.fromEntries(tiles.map((t) => [t.id, t]));

test("CPU is the average, temperature the highest, with latency and loss from the device", () => {
  const tiles = byId(sensorTiles([sensor("cpu", 20), sensor("cpu", 48), sensor("memory", 61), sensor("temperature", 33), sensor("temperature", 41)], [], device()));
  assert.equal(tiles.cpu.value, "34%");
  assert.equal(tiles.memory.value, "61%");
  assert.equal(tiles.temperature.value, "41 °C");
  assert.equal(tiles.rtt.value, "3.1 ms");
  assert.equal(tiles.loss.value, "0%");
  assert.equal(tiles.ports, undefined);
});

test("a device without temperature sensors has no Suhu tile", () => {
  const ids = sensorTiles([sensor("cpu", 1)], [], device()).map((t) => t.id);
  assert.deepEqual(ids, ["cpu", "rtt", "loss"]);
});

test("52 ports, 38 up and 2 admin down", () => {
  const ports = Array.from({ length: 52 }, (_, i) => port(i + 1, i < 38 ? {} : i < 50 ? { oper_status: 2 } : { admin_status: 2, oper_status: 2 }));
  ports.push(port(99, { name: "Vlan1" }));
  const t = byId(sensorTiles([], ports, device())).ports;
  assert.equal(t.value, "38 dari 52");
  assert.equal(t.note, "2 admin down");
});

test("no note without admin-down ports", () => {
  assert.equal(byId(sensorTiles([], [port(1)], device())).ports.note, undefined);
});

test("a device never polled has no latency or loss, and one that does not answer no latency", () => {
  assert.deepEqual(sensorTiles([], [], device({ last_polled_at: null })), []);
  const tiles = byId(sensorTiles([], [], device({ icmp_rtt_ms: 0, icmp_loss: 1 })));
  assert.equal(tiles.rtt, undefined);
  assert.equal(tiles.loss.value, "100%");
});

test("the CPU sparkline averages the cores, the temperature one takes the hottest", () => {
  const series = [{ label: "a", points: [[1, 10], [2, 30]] }, { label: "b", points: [[1, 20]] }];
  assert.deepEqual(sparkPoints("cpu", series), [[1, 15], [2, 30]]);
  assert.deepEqual(sparkPoints("temperature", series), [[1, 20], [2, 30]]);
});
