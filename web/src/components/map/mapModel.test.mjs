// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import dagre from "@dagrejs/dagre";
import { buildModel, collapse, edgeLabel, edgeStyle, edgeWidth, layout, mapModes, nodeName, nodeRing, savedPositions, siteLabel, visibleGraph, worstStatus } from "./mapModel.ts";

const node = (i, over = {}) => ({
  id: `d:${i}`, device_id: i, name: `sw-${i}`, ip: `10.0.0.${i}`, status: "up", reason: "", vendor: "", model: "",
  tenant_id: 1, tenant_name: "A", site: "1|HQ", rtt_ms: 2, external: false, ...over,
});
const edge = (from, to, over = {}) => ({
  id: `p:${to}:${from}`, from: `d:${from}`, to: `d:${to}`, kind: "parent", from_port: "", to_port: "",
  status: "up", util: null, speed_bps: 0, in_bps: 0, out_bps: 0, ...over,
});
const topo = (nodes, edges = [], sites) => ({
  nodes, edges,
  sites: sites ?? [...new Set(nodes.filter((n) => !n.external).map((n) => n.site))].map((key) => ({ key, label: key.split("|")[1] || "Tanpa lokasi", tenant_id: 1 })),
});

test("an empty topology builds and lays out", () => {
  const m = buildModel(topo([]));
  assert.equal(m.nodes.length, 0);
  const p = layout(m, {});
  assert.deepEqual(p.pos, {});
  assert.deepEqual(p.boxes, []);
});

test("devices without a location all go to Tanpa lokasi", () => {
  const m = buildModel(topo([node(1, { site: "1|" }), node(2, { site: "1|" })], [], []));
  assert.equal(m.sites.length, 1);
  assert.equal(m.sites[0].label, "Tanpa lokasi");
  assert.deepEqual(m.sites[0].nodes, ["d:1", "d:2"]);
});

test("the external node belongs to no site", () => {
  const m = buildModel(topo([node(1), { ...node(0), id: "ext:gnc", external: true, site: "" }]));
  assert.equal(m.sites.length, 1);
  assert.deepEqual(m.sites[0].nodes, ["d:1"]);
});

const fleet = (n, sites) => Array.from({ length: n }, (_, i) => node(i + 1, { site: `1|S${i % sites}` }));

test("300 nodes in 6 sites collapse into 6, keeping the worst status", () => {
  const nodes = fleet(300, 6);
  nodes[0].status = "warning"; // site 0
  nodes[6].status = "down"; // site 0
  nodes[1].status = "warning"; // site 1
  const edges = [edge(1, 2), edge(7, 8), edge(1, 7)]; // two across sites 0-1, one inside site 0
  const c = collapse(layout(buildModel(topo(nodes, edges)), {}));
  assert.equal(c.nodes.length, 6);
  assert.equal(c.nodes.reduce((a, n) => a + n.count, 0), 300);
  const by = Object.fromEntries(c.nodes.map((n) => [n.id, n]));
  assert.equal(by["s:1|S0"].status, "down");
  assert.equal(by["s:1|S1"].status, "warning");
  assert.equal(by["s:1|S2"].status, "up");
  assert.equal(c.edges.length, 1);
  assert.equal(c.edges[0].count, 2);
  assert.deepEqual(c.boxes, []);
  for (const n of c.nodes) assert.ok(c.pos[n.id].every(Number.isFinite));
});

test("an expanded site keeps its devices", () => {
  const c = collapse(layout(buildModel(topo(fleet(90, 3))), {}), 60, new Set(["1|S0"]));
  assert.equal(c.nodes.length, 32);
  assert.deepEqual(c.boxes.map((b) => b.key), ["1|S0"]);
});

test("59 nodes stay as they are", () => {
  const p = layout(buildModel(topo(fleet(59, 3))), {});
  assert.equal(collapse(p), p);
});

test("saved positions win over dagre's", () => {
  const m = buildModel(topo([node(1), node(2)], [edge(1, 2)]));
  const p = layout(m, { "d:2": [900, -40] });
  assert.deepEqual(p.pos["d:2"], [900, -40]);
});

test("a new node is placed next to its saved neighbours", () => {
  const m = buildModel(topo([node(1), node(2)], [edge(1, 2)]));
  const auto = layout(m, {});
  const p = layout(m, { "d:1": [5000, 5000] });
  assert.equal(p.pos["d:2"][0] - 5000, auto.pos["d:2"][0] - auto.pos["d:1"][0]);
  assert.equal(p.pos["d:2"][1] - 5000, auto.pos["d:2"][1] - auto.pos["d:1"][1]);
});

test("a new node never lands on a saved one", () => {
  const m = buildModel(topo([node(1), node(2), node(3)], [edge(1, 2), edge(1, 3)]));
  const auto = layout(m, {});
  const p = layout(m, { "d:1": auto.pos["d:1"], "d:2": auto.pos["d:3"] });
  assert.notDeepEqual(p.pos["d:3"], p.pos["d:2"]);
});

test("a saved site box position moves devices that have none of their own", () => {
  const m = buildModel(topo([node(1), node(2)]));
  const p = layout(m, { "s:1|HQ": [3000, 2000] });
  const box = p.boxes[0];
  assert.equal(box.x + box.w / 2, 3000);
  assert.equal(box.y + box.h / 2, 2000);
});

test("saved positions cover every node and site box", () => {
  const p = layout(buildModel(topo([node(1), node(2, { site: "1|" })])), {});
  assert.deepEqual(Object.keys(savedPositions(p)).sort(), ["d:1", "d:2", "s:1|", "s:1|HQ"]);
});

test("unlinked devices of a site wrap into rows", () => {
  const p = layout(buildModel(topo(fleet(30, 1))), {});
  const b = p.boxes[0];
  assert.ok(b.w / b.h < 4, `${b.w} x ${b.h}`);
});

test("utilisation bins", () => {
  const e = (util) => edgeStyle(edge(1, 2, { util }), "util");
  assert.equal(e(49.9).color, "var(--led-up)");
  assert.equal(e(50).color, "var(--led-warning)");
  assert.deepEqual(e(79.9), { color: "var(--led-warning)", dashed: false, label: "79%" });
  assert.equal(e(80).color, "var(--led-down)");
  assert.deepEqual(e(null), { color: "var(--led-unreachable)", dashed: false });
});

test("down and stale links are dashed grey in every mode", () => {
  for (const status of ["down", "stale"])
    for (const mode of ["status", "util", "latency"])
      assert.deepEqual(edgeStyle(edge(1, 2, { status, util: 90 }), mode), { color: "var(--led-unreachable)", dashed: true });
});

test("latency bins are under 10, 10 to 50, over 50 ms", () => {
  const ring = (rtt_ms, status = "up") => nodeRing({ ...node(1), rtt_ms, status, count: 1 }, "latency").tone;
  assert.equal(ring(9.9), "up");
  assert.equal(ring(10), "warning");
  assert.equal(ring(50), "warning");
  assert.equal(ring(50.1), "down");
  assert.equal(ring(0), "unknown");
  assert.equal(ring(3, "down"), "unknown");
});

test("status rings differ in line style, not only colour", () => {
  const ring = (status) => nodeRing({ ...node(1), status, count: 1 }, "status");
  const looks = ["up", "down", "unreachable", "unknown"].map((s) => `${ring(s).width}/${ring(s).dash}`);
  assert.equal(new Set(looks).size, 4);
});

test("worst status ranks down over warning over up", () => {
  assert.equal(worstStatus(["up", "warning"]), "warning");
  assert.equal(worstStatus(["warning", "down", "up"]), "down");
  assert.equal(worstStatus([]), "up");
});

test("a site box is wide enough for its name", () => {
  const long = "PT Demo Nusantara, DC Cyber Jakarta";
  const p = layout(buildModel(topo([node(1)], [], [{ key: "1|HQ", label: long, tenant_id: 1 }])), {});
  const b = p.boxes[0];
  assert.ok(b.w >= long.length * 7, `${b.w}`);
  assert.equal(b.x + b.w / 2, p.pos["d:1"][0]);
});

test("many leaves of one parent wrap into rows", () => {
  const nodes = fleet(31, 1);
  const p = layout(buildModel(topo(nodes, nodes.slice(1).map((n) => edge(1, n.device_id)))), {});
  const b = p.boxes[0];
  assert.ok(b.w / b.h < 4, `${b.w} x ${b.h}`);
});

test("boxes of neighbouring sites with long names do not overlap", () => {
  const site = (i, key) => node(i, { site: `1|${key}` });
  const nodes = [site(1, "a"), site(2, "b"), site(3, "b"), site(4, "c"), site(5, "c"), site(6, "d")];
  const sites = ["DC Cyber Jakarta", "POP Bekasi", "Kantor pusat", "Cabang Bogor"].map((name, i) => ({ key: `1|${"abcd"[i]}`, label: `PT Demo Nusantara, ${name}`, tenant_id: 1 }));
  const { boxes } = layout(buildModel(topo(nodes, [edge(1, 2), edge(2, 3), edge(1, 4), edge(4, 5), edge(1, 6)], sites)), {});
  for (const a of boxes)
    for (const b of boxes)
      if (a.key < b.key) assert.ok(a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y, `${a.key} over ${b.key}`);
});

test("dagre runs once per structure, however often devices move", (t) => {
  const run = t.mock.method(dagre, "layout");
  const nodes = fleet(70, 2);
  const graph = () => buildModel(topo(nodes, [edge(1, 3), edge(2, 4)]));
  const first = layout(graph(), {});
  const all = savedPositions(first);
  const moved = layout(graph(), { ...all, "d:1": [9000, 9000] });
  assert.deepEqual(moved.pos["d:1"], [9000, 9000]);
  assert.deepEqual(moved.pos["d:5"], first.pos["d:5"]);
  layout(graph(), { "d:1": [1, 2] }); // partly saved
  assert.equal(run.mock.callCount(), 1);
  layout(buildModel(topo(nodes, [edge(1, 3)])), {}); // a link less
  assert.equal(run.mock.callCount(), 2);
});

test("siteLabel keeps a site name inside its box: whole, else the location, else cut", () => {
  const l = (w, label = "CV Contoh Jaya, Cabang Bogor") => siteLabel(label, "CV Contoh Jaya", w);
  assert.equal(l(300), "CV Contoh Jaya, Cabang Bogor");
  assert.equal(l(120), "Cabang Bogor");
  assert.equal(l(70), "Cabang Bo…");
  assert.equal(l(10), "Cab…");
  // a label without the customer's name is only cut
  assert.equal(siteLabel("Gudang Cikarang Barat", "CV Contoh Jaya", 70), "Gudang Ci…");
});

test("nodeName cuts a name to the room beside it, never below eight letters", () => {
  assert.equal(nodeName("router-cabang-bogor", 200), "router-cabang-bogor");
  assert.equal(nodeName("router-cabang-bogor", 74), "router-ca…");
  assert.equal(nodeName("router-cabang-bogor", 10), "router-…");
  assert.equal(nodeName("a-very-long-device-name-indeed", Infinity), "a-very-long-device-n…");
});

const physical = (from, to, over = {}) =>
  edge(from, to, { id: `n:${from}:${to}`, kind: "lldp", from_port: "Gi1/0/1", to_port: "ether1", parent: false, ...over });

test("port labels show from zoom 1, and never on parent links", () => {
  assert.equal(edgeLabel(physical(1, 2), 0.8), null);
  assert.equal(edgeLabel(physical(1, 2), 1), "Gi1/0/1 ↔ ether1");
  assert.equal(edgeLabel(physical(1, 2), 1.2), "Gi1/0/1 ↔ ether1");
  assert.equal(edgeLabel(edge(1, 2, { from_port: "a", to_port: "b" }), 1.2), null);
  assert.equal(edgeLabel(physical(1, 2, { to_port: "" }), 1.2), "Gi1/0/1");
  assert.equal(edgeLabel(physical(1, 2, { from_port: "", to_port: "" }), 1.2), null);
});

const unmonitored = (key) => ({ ...node(0), id: `u:${key}`, device_id: undefined, status: "", tenant_id: 0, unmonitored: true });
const withUnmonitored = () => topo([node(1), node(2), unmonitored("x")], [physical(1, 2), { ...physical(1, 0), id: "n:u", to: "u:x" }]);

test("unmonitored neighbours and their links are hidden unless asked for", () => {
  const off = visibleGraph(withUnmonitored(), false);
  assert.deepEqual(off.nodes.map((n) => n.id), ["d:1", "d:2"]);
  assert.deepEqual(off.edges.map((e) => e.id), ["n:1:2"]);
  const on = visibleGraph(withUnmonitored(), true);
  assert.equal(on.nodes.length, 3);
  assert.equal(on.edges.length, 2);
});

test("physical links are thicker than parent links, also between collapsed sites", () => {
  assert.ok(edgeWidth(physical(1, 2), false) > edgeWidth(edge(1, 2), false));
  assert.ok(edgeWidth(physical(1, 2), true) > edgeWidth(physical(1, 2), false));
  const nodes = fleet(70, 2);
  const c = collapse(layout(buildModel(topo(nodes, [edge(1, 2), physical(3, 4)])), {}));
  assert.equal(c.edges[0].kind, "lldp");
});

test("an unmonitored node has a dashed ring of its own", () => {
  const ring = nodeRing({ ...unmonitored("x") }, "status");
  assert.equal(ring.tone, "unknown");
  assert.ok(ring.dash);
});

test("an unmonitored neighbour does not change what a collapsed site says", () => {
  const nodes = [...fleet(70, 1), { ...unmonitored("x"), site: "1|S0" }];
  const [site] = collapse(layout(buildModel(topo(nodes)), {})).nodes;
  assert.equal(site.status, "up");
  assert.equal(site.count, 70);
});

test("utilisation is offered once a physical link carries a figure", () => {
  assert.deepEqual(mapModes(topo([node(1)], [edge(1, 2)])), ["status", "latency"]);
  assert.deepEqual(mapModes(topo([node(1)], [edge(1, 2), physical(1, 2, { util: 0 })])), ["status", "util", "latency"]);
});

test("port names never take a click meant for a device", () => {
  // They are drawn above the nodes and are wider than a short link.
  const css = readFileSync(new URL("../../styles/map.css", import.meta.url), "utf8");
  assert.match(css, /(^|\n)\.map-ports\s*\{[^}]*pointer-events:\s*none;/);
  // The line still opens the link and shows the names on hover.
  assert.doesNotMatch(css, /\.map-edge(\s*>\s*line)?\s*\{[^}]*pointer-events:\s*none/);
});

test("a link that replaces a parent edge ranks the parent above the child", () => {
  // It runs From the parent, here the device with the higher id.
  const m = buildModel(topo([node(1), node(2)], [physical(2, 1, { parent: true })]));
  const { pos } = layout(m, {});
  assert.ok(pos["d:2"][1] < pos["d:1"][1], `parent ${pos["d:2"]} child ${pos["d:1"]}`);
});
