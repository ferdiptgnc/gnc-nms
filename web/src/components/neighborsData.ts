// What the neighbour views decide, apart from how they look: the order of the
// entries, what may be said about each and where "Pantau" leads.
import type { Neighbor, Topology, TopologyNode } from "../api";
import { isIP } from "./deviceFormData.ts";

const natural = new Intl.Collator("en", { numeric: true });

/**
 * linked: a monitored device the viewer may see. masked: monitored, but outside
 * the viewer's scope, so only what our own device reported is shown.
 */
export type NeighborKind = "linked" | "masked" | "unmonitored";

export function neighborKind(n: Pick<Neighbor, "remote_device_id" | "remote_outside_scope">): NeighborKind {
  if (n.remote_outside_scope) return "masked";
  return n.remote_device_id === null ? "unmonitored" : "linked";
}

/** Matched before unmatched, then by local port: ether2 before ether10. */
export function sortNeighbors(rows: Neighbor[]): Neighbor[] {
  const rank = (n: Neighbor) => (neighborKind(n) === "unmonitored" ? 1 : 0);
  return [...rows].sort(
    (a, b) => rank(a) - rank(b) || natural.compare(a.local_port, b.local_port) || natural.compare(a.remote_name, b.remote_name),
  );
}

export function neighborSummary(rows: Neighbor[]): { total: number; unmatched: number } {
  return { total: rows.length, unmatched: rows.filter((n) => neighborKind(n) === "unmonitored").length };
}

/** "name, port" of the neighbour on a port, or null. One that is still there goes before a missing one. */
export function portNeighbor(rows: Neighbor[], portId: number): string | null {
  const on = sortNeighbors(rows.filter((n) => n.local_port_id === portId));
  const n = on.find((x) => !x.missing) ?? on[0];
  return n ? [n.remote_name, n.remote_port].filter(Boolean).join(", ") : null;
}

const MAC = /^([0-9a-f]{2}[:-]){5}[0-9a-f]{2}$|^([0-9a-f]{4}\.){2}[0-9a-f]{4}$/;

/** The host name to add a neighbour by, as the server's NormalizeName makes it. */
function hostName(node: TopologyNode): string {
  const name = node.name.trim().toLowerCase();
  // A node without a sysName is named by its chassis or address: no host name.
  if (MAC.test(name) || name === node.ip) return "";
  return isIP(name) ? name : name.split(".")[0];
}

/**
 * The add-device form for an unmonitored map node, filled in from the first
 * link to a monitored device, and the customer that device belongs to.
 */
export function unmonitoredLink(t: Topology, node: TopologyNode): { href: string; tenant: number } | null {
  for (const e of t.edges) {
    const other = e.from === node.id ? e.to : e.to === node.id ? e.from : "";
    const by = other.startsWith("d:") ? t.nodes.find((n) => n.id === other) : undefined;
    if (!by) continue;
    const values = { ip: node.ip, hostname: hostName(node), tenant: String(by.tenant_id || ""), parent: String(by.device_id ?? "") };
    const query = Object.entries(values)
      .filter(([, v]) => v)
      .map(([k, v]) => `${k}=${encodeURIComponent(v)}`)
      .join("&");
    return { href: `/devices/new?${query}`, tenant: by.tenant_id };
  }
  return null;
}
