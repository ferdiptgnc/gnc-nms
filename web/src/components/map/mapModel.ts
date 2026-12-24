// The network map without the drawing: grouping, layout (dagre), collapsing of
// large maps and how links and rings look in each mode. Coordinates are map
// units; a node's position and a site box's saved position are centres.
import dagre from "@dagrejs/dagre";
import type { Status, Topology, TopologyEdge, TopologyNode } from "../../api";

export type MapMode = "status" | "util" | "latency";
export type Pos = [number, number];
export type Positions = Record<string, Pos>;
/** A device, the external node, or (count > 1 possible) a collapsed site. */
export type MapNode = TopologyNode & { count: number; collapsed?: boolean };
/** count is how many links a line between collapsed sites stands for. */
export type MapEdge = TopologyEdge & { count: number };
export type MapSite = { key: string; label: string; nodes: string[] };
export type MapModel = { nodes: MapNode[]; edges: MapEdge[]; sites: MapSite[] };
export type Box = { key: string; label: string; nodes: string[]; x: number; y: number; w: number; h: number };
export type Positioned = MapModel & { pos: Positions; boxes: Box[] };

/** The modes worth offering: utilisation only when some link has a figure. */
export function mapModes(t: Topology): MapMode[] {
  return t.edges.some((e) => e.util !== null) ? ["status", "util", "latency"] : ["status", "latency"];
}

/** The map with or without the neighbours that are not monitored yet. */
export function visibleGraph(t: Topology, showUnmonitored: boolean): Topology {
  if (showUnmonitored) return t;
  const hidden = new Set(t.nodes.filter((n) => n.unmonitored).map((n) => n.id));
  if (!hidden.size) return t;
  return {
    ...t,
    nodes: t.nodes.filter((n) => !hidden.has(n.id)),
    edges: t.edges.filter((e) => !hidden.has(e.from) && !hidden.has(e.to)),
  };
}

/** The port names of a physical link from this zoom on; below it they show only on hover. */
export function edgeLabel(e: TopologyEdge, zoom: number): string | null {
  if (e.kind === "parent" || zoom < 1) return null;
  return [e.from_port, e.to_port].filter(Boolean).join(" ↔ ") || null;
}

/** A cable is drawn thicker than a configured parent link. */
export function edgeWidth(e: TopologyEdge, selected: boolean): number {
  if (selected) return 5;
  return e.kind === "parent" ? 1.5 : 3;
}

export const NO_LOCATION = "Tanpa lokasi";
export const COLLAPSE_AT = 60;

/** The room a node takes in the layout, label included. */
const NODE_W = 124;
const NODE_H = 84;
/** Room between the centres of a box's outer nodes and its sides. */
const PAD = { left: 76, right: 76, top: 58, bottom: 60 };

export const siteNodeId = (key: string) => `s:${key}`;

export function buildModel(t: Topology): MapModel {
  const labels = new Map(t.sites.map((s) => [s.key, s.label]));
  const sites = new Map<string, MapSite>();
  const nodes = t.nodes.map((n) => ({ ...n, count: 1 }));
  for (const n of nodes) {
    if (n.external) continue;
    const key = n.site || `${n.tenant_id}|`;
    let s = sites.get(key);
    if (!s) {
      s = { key, label: labels.get(key) ?? (key.slice(key.indexOf("|") + 1) || NO_LOCATION), nodes: [] };
      sites.set(key, s);
    }
    s.nodes.push(n.id);
  }
  const known = new Set(nodes.map((n) => n.id));
  const edges = t.edges.filter((e) => known.has(e.from) && known.has(e.to) && e.from !== e.to).map((e) => ({ ...e, count: 1 }));
  return { nodes, edges, sites: [...sites.values()] };
}

// dagre takes around 100 ms for a few hundred devices, far too long for every
// step of a drag. Its result depends only on what is in the key, so the last
// one is kept.
let last: { key: string; pos: Positions } | undefined;

function auto(m: MapModel): Positions {
  const key = JSON.stringify([
    m.nodes.map((n) => n.id),
    m.edges.map((e) => [e.from, e.to]),
    m.sites.map((s) => [s.key, s.nodes, s.nodes.length <= 3 ? s.label : ""]),
  ]);
  if (last?.key !== key) last = { key, pos: place(m) };
  return last.pos;
}

/** dagre's placement of the model. */
function place(m: MapModel): Positions {
  const g = new dagre.graphlib.Graph({ compound: true });
  g.setGraph({ rankdir: "TB", nodesep: 56, ranksep: 24 });
  g.setDefaultEdgeLabel(() => ({}));
  for (const s of m.sites) g.setNode(siteNodeId(s.key), {});
  // A box of few devices is as wide as its name: keep that much room.
  const width = new Map<string, number>();
  for (const s of m.sites) if (s.nodes.length <= 3) for (const id of s.nodes) width.set(id, Math.max(NODE_W, labelWidth(s.label) - 40));
  for (const n of m.nodes) g.setNode(n.id, { width: width.get(n.id) ?? NODE_W, height: NODE_H });
  for (const s of m.sites) for (const id of s.nodes) g.setParent(id, siteNodeId(s.key));
  const linked = new Set<string>();
  const parents = new Set<string>();
  for (const e of m.edges) {
    linked.add(e.from);
    linked.add(e.to);
    parents.add(e.from);
  }
  // Many devices side by side make one very long row. The layout wraps them:
  // below its cols-th, each hangs from the one above it instead of from the
  // parent. These edges only steer dagre; the drawn links are the model's.
  const wrap = (ids: string[], parent?: string) => {
    const cols = Math.max(3, Math.ceil(Math.sqrt(ids.length * 1.6)));
    ids.forEach((id, i) => {
      if (i >= cols) g.setEdge(ids[i - cols], id);
      else if (parent) g.setEdge(parent, id);
    });
  };
  const leaves = new Map<string, string[]>();
  const up = new Map<string, number>();
  for (const e of m.edges) up.set(e.to, (up.get(e.to) ?? 0) + 1);
  for (const e of m.edges) {
    if (!parents.has(e.to) && up.get(e.to) === 1) leaves.set(e.from, [...(leaves.get(e.from) ?? []), e.to]);
    else g.setEdge(e.from, e.to);
  }
  for (const [parent, ids] of leaves) wrap(ids, parent);
  // Devices without links: per box, and one group for the collapsed sites and
  // the external node, which are in no box.
  const boxed = new Set(m.sites.flatMap((s) => s.nodes));
  for (const group of [...m.sites.map((s) => s.nodes), m.nodes.filter((n) => !boxed.has(n.id)).map((n) => n.id)]) {
    wrap(group.filter((id) => !linked.has(id)));
  }
  dagre.layout(g);
  const pos: Positions = {};
  for (const n of m.nodes) {
    const l = g.node(n.id);
    pos[n.id] = [Math.round(l.x ?? 0), Math.round(l.y ?? 0)];
  }
  return pos;
}

/** Room for a site name on its box, at about 7 units a letter. */
const labelWidth = (label: string) => label.length * 7 + 24;

/** The box around the nodes, at least as wide as its name. */
function boxOf(ids: string[], pos: Positions, label: string) {
  const xs = ids.map((id) => pos[id][0]);
  const ys = ids.map((id) => pos[id][1]);
  const left = Math.min(...xs) - PAD.left;
  const y = Math.min(...ys) - PAD.top;
  const inner = Math.max(...xs) + PAD.right - left;
  const w = Math.max(inner, labelWidth(label));
  return { x: left - (w - inner) / 2, y, w, h: Math.max(...ys) + PAD.bottom - y };
}

/** The mean width of a letter of a site name on screen, 12px. */
const SITE_CHAR = 6.4;

/**
 * siteLabel is a site's name cut to a box `width` screen pixels wide: the
 * whole "customer, location", else the location alone, else its start.
 */
export function siteLabel(label: string, tenant: string, width: number): string {
  const max = Math.floor(width / SITE_CHAR);
  if (label.length <= max) return label;
  const short = tenant && label.startsWith(`${tenant}, `) ? label.slice(tenant.length + 2) : label;
  if (short.length <= max) return short;
  return `${short.slice(0, Math.max(3, max - 1)).trimEnd()}…`;
}

/**
 * nodeName is a device's name cut to the `room` screen pixels between it and
 * its neighbour: at most 21 letters, and eight are always left.
 */
export function nodeName(name: string, room: number): string {
  const max = Math.min(21, Math.max(8, Math.floor(room / 7)));
  return name.length > max ? `${name.slice(0, max - 1)}…` : name;
}

const centre = (b: { x: number; y: number; w: number; h: number }): Pos => [b.x + b.w / 2, b.y + b.h / 2];

/**
 * layout places the model with dagre and lays saved positions over that. A
 * device without a saved position keeps dagre's offset from its saved
 * neighbours (or site, or site box), moving right past anything in the way.
 */
export function layout(m: MapModel, saved: Positions): Positioned {
  const computed = m.nodes.length ? auto(m) : {};
  const pos: Positions = {};
  for (const n of m.nodes) if (saved[n.id]) pos[n.id] = saved[n.id];
  const offset = (ids: string[]): Pos | null => {
    const at = ids.filter((id) => saved[id] && computed[id]);
    if (!at.length) return null;
    const sum = (i: 0 | 1) => at.reduce((a, id) => a + saved[id][i] - computed[id][i], 0) / at.length;
    return [sum(0), sum(1)];
  };
  const taken = (p: Pos) => Object.values(pos).some((q) => Math.abs(q[0] - p[0]) < NODE_W - 16 && Math.abs(q[1] - p[1]) < NODE_H - 16);
  const anySaved = m.nodes.some((n) => saved[n.id]);
  for (const n of m.nodes) {
    if (pos[n.id]) continue;
    const site = m.sites.find((s) => s.nodes.includes(n.id));
    const near = m.edges.flatMap((e) => (e.from === n.id ? [e.to] : e.to === n.id ? [e.from] : []));
    let d = offset(near) ?? offset(site?.nodes ?? []);
    if (!d && site && saved[siteNodeId(site.key)]) {
      const s = saved[siteNodeId(site.key)];
      const c = centre(boxOf(site.nodes, computed, site.label));
      d = [s[0] - c[0], s[1] - c[1]];
    }
    const p: Pos = [computed[n.id][0] + (d?.[0] ?? 0), computed[n.id][1] + (d?.[1] ?? 0)];
    if (anySaved) while (taken(p)) p[0] += NODE_W;
    pos[n.id] = p;
  }
  return { ...m, pos, boxes: m.sites.map((s) => ({ ...s, ...boxOf(s.nodes, pos, s.label) })) };
}

/** What a saved layout holds for p: every node and every site box. */
export function savedPositions(p: Positioned): Positions {
  const out: Positions = {};
  for (const n of p.nodes) out[n.id] = p.pos[n.id];
  for (const b of p.boxes) out[siteNodeId(b.key)] = centre(b);
  return out;
}

const RANK: Record<string, number> = { down: 5, unreachable: 4, flapping: 3, warning: 2, unknown: 1, up: 0 };

export function worstStatus(list: string[]): string {
  return list.reduce((worst, s) => ((RANK[s] ?? 1) > RANK[worst] ? s : worst), "up");
}

/**
 * collapse folds each site not in expanded into one node at the centre of its
 * box, when there are more devices than threshold. Devices do not move, so
 * zooming in shows them where the node stood.
 */
export function collapse(p: Positioned, threshold = COLLAPSE_AT, expanded: Set<string> = new Set()): Positioned {
  if (p.nodes.filter((n) => !n.external && !n.unmonitored).length <= threshold) return p;
  const into = new Map<string, string>();
  const byId = new Map(p.nodes.map((n) => [n.id, n]));
  const pos: Positions = {};
  const nodes: MapNode[] = [];
  for (const b of p.boxes) {
    if (expanded.has(b.key)) continue;
    const all = b.nodes.map((id) => byId.get(id)!);
    const id = siteNodeId(b.key);
    for (const n of all) into.set(n.id, id);
    // Unmonitored neighbours have no status and are not counted as devices.
    const members = all.filter((n) => !n.unmonitored);
    pos[id] = centre(b);
    nodes.push({
      id, name: b.label, ip: "", status: worstStatus(members.map((n) => n.status)), reason: "", vendor: "", model: "",
      tenant_id: members[0].tenant_id, tenant_name: members[0].tenant_name, site: b.key,
      rtt_ms: Math.max(0, ...members.filter((n) => n.status !== "down" && n.status !== "unreachable").map((n) => n.rtt_ms)),
      external: false, unmonitored: false, count: members.length, collapsed: true,
    });
  }
  for (const n of p.nodes) {
    if (into.has(n.id)) continue;
    pos[n.id] = p.pos[n.id];
    nodes.push(n);
  }
  const edges = new Map<string, MapEdge>();
  for (const e of p.edges) {
    const from = into.get(e.from) ?? e.from;
    const to = into.get(e.to) ?? e.to;
    if (from === to) continue;
    const key = `${from}>${to}`;
    const had = edges.get(key);
    if (!had) {
      edges.set(key, { ...e, id: from === e.from && to === e.to ? e.id : key, from, to });
      continue;
    }
    had.count += 1;
    had.id = key;
    if (e.kind !== "parent") had.kind = e.kind;
    if (e.status === "down" || had.status === "up") had.status = e.status;
    if (e.util !== null) had.util = Math.max(had.util ?? 0, e.util);
  }
  return { nodes, pos, edges: [...edges.values()], sites: p.sites, boxes: p.boxes.filter((b) => expanded.has(b.key)) };
}

export type EdgeStyle = { color: string; dashed: boolean; label?: string };

const GREY = "var(--led-unreachable)";

export function edgeStyle(e: TopologyEdge, mode: MapMode): EdgeStyle {
  if (e.status === "down" || e.status === "stale") return { color: GREY, dashed: true };
  if (mode !== "util") return { color: "var(--navMuted)", dashed: false };
  if (e.util === null) return { color: GREY, dashed: false };
  const tone = e.util >= 80 ? "down" : e.util >= 50 ? "warning" : "up";
  // Floored, so that a label never reads as the next bin.
  return { color: `var(--led-${tone})`, dashed: false, label: `${Math.floor(e.util)}%` };
}

/** tone picks the colour; width and dash tell states apart without it. */
export type Ring = { tone: Status; width: number; dash: string };

const LINE: Record<string, { width: number; dash: string }> = {
  up: { width: 2.5, dash: "" },
  warning: { width: 4, dash: "" },
  down: { width: 5, dash: "" },
  flapping: { width: 3, dash: "9 4" },
  unreachable: { width: 2.5, dash: "6 4" },
  unknown: { width: 2.5, dash: "2 3" },
};

export function nodeRing(n: Pick<MapNode, "status" | "rtt_ms" | "external" | "collapsed" | "unmonitored">, mode: MapMode): Ring {
  if (n.unmonitored) return { tone: "unknown", width: 2, dash: "4 3" };
  let tone = (LINE[n.status] ? n.status : "unknown") as Status;
  if (mode === "latency") {
    const silent = !n.collapsed && (n.status === "down" || n.status === "unreachable");
    tone = silent || !(n.rtt_ms > 0) ? "unknown" : n.rtt_ms < 10 ? "up" : n.rtt_ms <= 50 ? "warning" : "down";
  }
  if (n.external && n.status !== "down") tone = "unknown";
  return { tone, ...LINE[tone] };
}
