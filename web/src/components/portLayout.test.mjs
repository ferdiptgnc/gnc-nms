// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { faceplate, isPhysical, parsePortName, portColor, utilPercent } from "./portLayout.ts";

let nextId = 0;
const port = (name, over = {}) => ({
  id: ++nextId, if_index: nextId, name, descr: name, alias: "", type: 6, speed_bps: 1e9,
  admin_status: 1, oper_status: 1, in_bps: 0, out_bps: 0, ...over,
});
const seq = (prefix, from, to, over) => Array.from({ length: to - from + 1 }, (_, i) => port(`${prefix}${from + i}`, over));
const labels = (cells) => cells.map((c) => c && c.label);

test("physical ports are picked by ifType or name, and never VLANs, loopbacks, tunnels, bridges or aggregations", () => {
  for (const name of ["sfp1", "qsfp-1", "ether1", "ge-0/0/1", "xe-0/0/1", "Gi1/0/1", "Te1/1/1", "Fa0/1", "Eth1/1", "TwentyFiveGigE1/0/1", "port1"]) {
    assert.ok(isPhysical(port(name, { type: 0 })), name);
  }
  for (const type of [6, 62, 117]) assert.ok(isPhysical(port("wan1", { type })), `ifType ${type}`);
  assert.ok(!isPhysical(port("wan1", { type: 1 })));
  for (const name of ["Vlan10", "vlan1", "lo", "Lo0", "loopback0", "Tunnel1", "bridge-local", "bond0", "Port-channel1", "Po1"]) {
    assert.ok(!isPhysical(port(name)), name);
  }
  // "po" only counts as a port channel before a number.
  assert.ok(isPhysical(port("port1", { type: 0 })));
  // A port with no name is judged by its description.
  assert.ok(isPhysical(port("", { descr: "ether9", type: 0 })));
});

test("port names split into a prefix and a number path", () => {
  assert.deepEqual(parsePortName("Gi1/0/48"), { prefix: "Gi", path: [1, 0, 48] });
  assert.deepEqual(parsePortName("ether12"), { prefix: "ether", path: [12] });
  assert.deepEqual(parsePortName("ge-0/0/3"), { prefix: "ge-", path: [0, 0, 3] });
  assert.deepEqual(parsePortName("sfp-sfpplus1"), { prefix: "sfp-sfpplus", path: [1] });
  assert.deepEqual(parsePortName("TenGigabitEthernet 0/25"), { prefix: "TenGigabitEthernet ", path: [0, 25] });
  assert.equal(parsePortName("dmz"), null);
});

test("a C2960X is one unit: 48 ports in 4 blocks of 12 with odd ports on top, the Te uplinks on the right", () => {
  const f = faceplate([...seq("Gi1/0/", 1, 48), ...seq("Te1/0/", 1, 4)]);
  assert.equal(f.units.length, 1);
  const [u] = f.units;
  assert.equal(u.main.length, 1);
  const { blocks } = u.main[0];
  assert.equal(blocks.length, 4);
  assert.deepEqual(labels(blocks[0].top), ["1", "3", "5", "7", "9", "11"]);
  assert.deepEqual(labels(blocks[0].bottom), ["2", "4", "6", "8", "10", "12"]);
  assert.deepEqual(labels(blocks[3].bottom), ["38", "40", "42", "44", "46", "48"]);
  assert.equal(u.side.length, 1);
  assert.deepEqual(u.side[0].ports.map((c) => c.label), ["1", "2", "3", "4"]);
});

test("stack members are separate units", () => {
  const f = faceplate([...seq("Gi2/0/", 1, 24), ...seq("Gi1/0/", 1, 24)]);
  assert.deepEqual(f.units.map((u) => u.id), [1, 2]);
  assert.equal(f.units[0].main[0].blocks.length, 2);
});

test("a MikroTik is one unit with ether ports in two rows and the SFP on the right", () => {
  const f = faceplate([port("sfp-sfpplus1"), ...seq("ether", 1, 5)]);
  assert.equal(f.units.length, 1);
  assert.deepEqual(labels(f.units[0].main[0].blocks[0].top), ["1", "3", "5"]);
  assert.deepEqual(labels(f.units[0].main[0].blocks[0].bottom), ["2", "4", null]);
  assert.deepEqual(f.units[0].side.map((g) => g.prefix), ["sfp-sfpplus"]);
});

test("Fortinet port1 to port8 parses, and a physical port without a number keeps its name on the right", () => {
  const f = faceplate([...seq("port", 1, 8), port("dmz")]);
  assert.equal(f.units[0].main[0].blocks[0].top.length, 4);
  assert.deepEqual(f.units[0].side.flatMap((g) => g.ports.map((c) => c.label)), ["dmz"]);
});

test("a group numbered from 0 has its even ports on top, and a gap leaves its place empty", () => {
  const f = faceplate([...seq("ge-0/0/", 0, 3), ...seq("ge-0/0/", 6, 7)]);
  const [b] = f.units[0].main[0].blocks;
  assert.deepEqual(labels(b.top), ["0", "2", null, "6"]);
  assert.deepEqual(labels(b.bottom), ["1", "3", null, "7"]);
});

test("VLAN and bridge ports are not drawn", () => {
  const f = faceplate([...seq("ether", 1, 3), port("vlan10"), port("bridge1")]);
  assert.equal(f.units[0].side[0].ports.length, 3);
  assert.equal(f.units[0].main.length, 0);
});

test("more than 96 physical ports, or no name that parses, means no faceplate", () => {
  assert.ok(faceplate(seq("Gi1/0/", 1, 96)));
  assert.equal(faceplate(seq("Gi1/0/", 1, 97)), null);
  assert.equal(faceplate([port("wan"), port("dmz")]), null);
  assert.equal(faceplate([port("vlan1")]), null);
  assert.equal(faceplate([]), null);
});

test("port colour follows the busier direction", () => {
  const at = (pct, over) => portColor(port("Gi1/0/1", { speed_bps: 1000, in_bps: 0, out_bps: pct * 10, ...over }));
  assert.equal(at(9.99), "low");
  assert.equal(at(10), "mid");
  assert.equal(at(50), "mid");
  assert.equal(at(50.01), "high");
  assert.equal(at(80), "high");
  assert.equal(at(80.01), "crit");
  assert.equal(portColor(port("x1", { speed_bps: 1000, in_bps: 900, out_bps: 1 })), "crit");
  assert.equal(at(90, { oper_status: 2 }), "down");
  assert.equal(at(90, { oper_status: 2, admin_status: 2 }), "admin");
  assert.equal(at(90, { speed_bps: 0 }), "unknown");
  assert.equal(utilPercent(port("x1", { speed_bps: 0, in_bps: 5 })), 0);
});
