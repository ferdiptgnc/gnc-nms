// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { neighborKind, neighborSummary, portNeighbor, sortNeighbors, unmonitoredLink } from "./neighborsData.ts";

const nb = (id, over = {}) => ({
  id, protocol: "lldp", protocols: ["lldp"], local_port: `ether${id}`, local_port_id: id, remote_name: `sw-${id}`,
  remote_device_id: 100 + id, remote_outside_scope: false, remote_status: "up", remote_port: "Gi0/1", remote_mgmt_ip: "",
  remote_platform: "", remote_chassis_id: "", last_seen: "2026-12-20T00:00:00Z", missing: false, direction: "out", ...over,
});
const unmatched = { remote_device_id: null, remote_status: "" };

test("ports sort in natural order, matched before unmatched", () => {
  const rows = [
    nb(1, { local_port: "ether10" }),
    nb(2, { local_port: "ether1", ...unmatched }),
    nb(3, { local_port: "ether2" }),
    nb(4, { local_port: "Gi1/0/10" }),
    nb(5, { local_port: "Gi1/0/2" }),
  ];
  assert.deepEqual(sortNeighbors(rows).map((r) => r.local_port), ["ether2", "ether10", "Gi1/0/2", "Gi1/0/10", "ether1"]);
  assert.equal(rows[0].local_port, "ether10", "the input is left alone");
});

test("a masked neighbour is matched: it sorts before unmatched ones", () => {
  const rows = [nb(1, unmatched), nb(2, { remote_device_id: null, remote_outside_scope: true })];
  assert.deepEqual(sortNeighbors(rows).map((r) => r.id), [2, 1]);
});

test("summary counts all entries and the unmonitored ones, not the masked", () => {
  const rows = [nb(1), nb(2, unmatched), nb(3, { remote_device_id: null, remote_outside_scope: true })];
  assert.deepEqual(neighborSummary(rows), { total: 3, unmatched: 1 });
  assert.deepEqual(neighborSummary([]), { total: 0, unmatched: 0 });
});

test("only an unmonitored entry may be added to monitoring", () => {
  assert.equal(neighborKind(nb(1)), "linked");
  assert.equal(neighborKind(nb(1, unmatched)), "unmonitored");
  assert.equal(neighborKind(nb(1, { remote_device_id: null, remote_outside_scope: true })), "masked");
  assert.equal(neighborKind(nb(1, { remote_outside_scope: true })), "masked", "outside scope wins over an id");
});

test("portNeighbor is found by port id", () => {
  const rows = [nb(7, { local_port_id: 70, remote_name: "sw-ruijie" })];
  assert.equal(portNeighbor(rows, 70), "sw-ruijie, Gi0/1");
  assert.equal(portNeighbor(rows, 7), null);
  assert.equal(portNeighbor([nb(1, { remote_port: "" })], 1), "sw-1");
  assert.equal(portNeighbor([nb(1, { local_port_id: null })], 1), null);
});

test("portNeighbor takes the first of several, a present one before a missing one", () => {
  const at = { local_port_id: 9, local_port: "ether9" };
  const rows = [nb(1, { ...at, ...unmatched, remote_name: "phone" }), nb(2, { ...at, remote_name: "core" })];
  assert.equal(portNeighbor(rows, 9), "core, Gi0/1");
  rows[1].missing = true;
  assert.equal(portNeighbor(rows, 9), "phone, Gi0/1");
  rows[0].missing = true;
  assert.equal(portNeighbor(rows, 9), "core, Gi0/1");
});

const node = (id, over = {}) => ({ id, name: "", ip: "", tenant_id: 0, unmonitored: false, ...over });
const reporter = node("d:5", { device_id: 5, name: "core", tenant_id: 3 });
const linkTopo = (un) => ({ nodes: [reporter, un], edges: [{ id: "n:1", from: "d:5", to: un.id }] });
const query = (link) => Object.fromEntries(new URL(link.href, "http://x").searchParams);

test("an unmonitored node links to the add form through its reporter", () => {
  const un = node("u:a", { unmonitored: true, name: "  AP-Gudang.lan ", ip: "10.0.0.9" });
  const link = unmonitoredLink(linkTopo(un), un);
  assert.equal(link.tenant, 3);
  assert.equal(link.href, "/devices/new?ip=10.0.0.9&hostname=ap-gudang&tenant=3&parent=5");
});

test("empty values are left out, and values are encoded", () => {
  const un = node("u:b", { unmonitored: true, name: "Lantai 2 & 3" });
  assert.equal(unmonitoredLink(linkTopo(un), un).href, "/devices/new?hostname=lantai%202%20%26%203&tenant=3&parent=5");
});

test("a name that is an address is kept whole; a stand-in name is not a hostname", () => {
  const v4 = node("u:c", { unmonitored: true, name: "10.1.2.3", ip: "10.9.9.9" });
  assert.equal(query(unmonitoredLink(linkTopo(v4), v4)).hostname, "10.1.2.3");
  const v6 = node("u:d", { unmonitored: true, name: "FE80::1", ip: "" });
  assert.equal(query(unmonitoredLink(linkTopo(v6), v6)).hostname, "fe80::1");
  // The server names a node without sysName by its chassis or address.
  for (const name of ["aa:bb:cc:dd:ee:ff", "10.0.0.7"]) {
    const un = node("u:e", { unmonitored: true, name, ip: "10.0.0.7" });
    assert.equal(query(unmonitoredLink(linkTopo(un), un)).hostname, undefined);
  }
});

test("without a link to a device there is nothing to add it from", () => {
  const un = node("u:f", { unmonitored: true, name: "x" });
  assert.equal(unmonitoredLink({ nodes: [un], edges: [] }, un), null);
});
