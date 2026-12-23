// The port faceplate of a device page (spec 9.1): which interfaces are
// physical ports, how their names group into units, blocks and rows, and the
// colour bin of each. Pure, so node --test can run it.
import type { Port } from "../api";

/** ethernetCsmacd, fastEther and gigabitEthernet. */
const PHYSICAL_TYPES = [6, 62, 117];
const PHYSICAL_PREFIXES = ["sfp", "qsfp", "ether", "ge-", "xe-", "Gi", "Te", "Fa", "Eth", "TwentyFive", "port"];
/** VLANs, loopbacks, tunnels, bridges and aggregations, whatever their type; and subinterfaces (".100"). */
const LOGICAL = /^(vlan|loopback|lo(?![a-z])|tunnel|bridge|bond|port-channel|po\d)|\.\d+$/i;

const MAX_PORTS = 96;
/** A group of up to this many ports sits on the right instead of in two rows. */
const SIDE_MAX = 4;
/** Columns (of two ports) in one block of 12. */
const BLOCK_COLS = 6;

export const portName = (p: Pick<Port, "name" | "descr">): string => p.name || p.descr;

export function isPhysical(p: Port): boolean {
  const name = portName(p);
  if (LOGICAL.test(name)) return false;
  return PHYSICAL_TYPES.includes(p.type) || PHYSICAL_PREFIXES.some((x) => name.startsWith(x));
}

/** "Gi1/0/48" is prefix "Gi" and path [1,0,48]; a name that does not end in numbers is null. */
export function parsePortName(name: string): { prefix: string; path: number[] } | null {
  const m = /^(.*?)(\d+(?:\/\d+)*)$/.exec(name);
  return m ? { prefix: m[1], path: m[2].split("/").map(Number) } : null;
}

export interface FacePort { port: Port; label: string }
export interface Block { top: (FacePort | null)[]; bottom: (FacePort | null)[] }
export interface MainGroup { key: string; prefix: string; blocks: Block[] }
export interface SideGroup { key: string; prefix: string; ports: FacePort[] }
/** One stack member: a row of the faceplate. */
export interface Unit { id: number; main: MainGroup[]; side: SideGroup[] }

interface Group { unit: number; key: string; prefix: string; ports: { port: Port; n: number; label: string }[] }

/** twoRows puts odd numbers on top (even ones where the group starts at 0); a missing number leaves its place empty. */
function twoRows(ports: Group["ports"]): Block[] {
  const base = ports[0].n === 0 ? 0 : 1;
  const col = (n: number) => Math.floor((n - base) / 2);
  const last = col(ports[ports.length - 1].n);
  const blocks = new Map<number, Block>();
  for (const { port, n, label } of ports) {
    const c = col(n);
    const b = Math.floor(c / BLOCK_COLS);
    let block = blocks.get(b);
    if (!block) {
      const width = Math.min(BLOCK_COLS, last - b * BLOCK_COLS + 1);
      block = { top: Array(width).fill(null), bottom: Array(width).fill(null) };
      blocks.set(b, block);
    }
    block[(n - base) % 2 === 0 ? "top" : "bottom"][c % BLOCK_COLS] = { port, label };
  }
  return [...blocks.values()];
}

/**
 * faceplate lays the physical ports out as the front of the device. It is
 * null above 96 ports or when no name parses: the page then lists the ports
 * in a table.
 */
export function faceplate(ports: Port[]): { units: Unit[] } | null {
  const physical = ports.filter(isPhysical).sort((a, b) => a.if_index - b.if_index);
  if (physical.length > MAX_PORTS) return null;
  const parsed = physical.map((port) => ({ port, at: parsePortName(portName(port)) }));
  if (!parsed.some((x) => x.at)) return null;
  // Stack members: the first number of a path of three or more.
  const stacked = parsed.flatMap((x) => (x.at && x.at.path.length >= 3 ? [x.at.path[0]] : []));
  const first = stacked.length ? Math.min(...stacked) : 0;

  const groups = new Map<string, Group>();
  for (const { port, at } of parsed) {
    const unit = at && at.path.length >= 3 ? at.path[0] : first;
    const key = at ? `${at.prefix}${at.path.slice(0, -1).join("/")}` : "";
    const id = `${unit}:${key}`;
    let group = groups.get(id);
    if (!group) groups.set(id, (group = { unit, key, prefix: at?.prefix ?? "", ports: [] }));
    const n = at ? at.path[at.path.length - 1] : 0;
    // A port without a number keeps its name, so that it is not lost.
    group.ports.push({ port, n, label: at ? String(n) : portName(port) });
  }

  const units = new Map<number, Unit>();
  for (const g of [...groups.values()].sort((a, b) => a.unit - b.unit)) {
    let unit = units.get(g.unit);
    if (!unit) units.set(g.unit, (unit = { id: g.unit, main: [], side: [] }));
    g.ports.sort((a, b) => a.n - b.n);
    if (g.key !== "" && g.ports.length > SIDE_MAX) unit.main.push({ key: g.key, prefix: g.prefix, blocks: twoRows(g.ports) });
    else unit.side.push({ key: g.key, prefix: g.prefix, ports: g.ports.map(({ port, label }) => ({ port, label })) });
  }
  return { units: [...units.values()] };
}

/** The busier direction as a percentage of the speed; 0 where the speed is unknown. */
export function utilPercent(p: Pick<Port, "in_bps" | "out_bps" | "speed_bps">): number {
  return p.speed_bps > 0 ? (Math.max(p.in_bps, p.out_bps) / p.speed_bps) * 100 : 0;
}

export type PortColor = "low" | "mid" | "high" | "crit" | "down" | "admin" | "unknown";

export function portColor(p: Port): PortColor {
  if (p.admin_status === 2) return "admin";
  if (p.oper_status !== 1) return "down";
  if (p.speed_bps <= 0) return "unknown";
  const u = utilPercent(p);
  if (u < 10) return "low";
  if (u <= 50) return "mid";
  if (u <= 80) return "high";
  return "crit";
}

/** A short name for a group's caption: "TenGigabitEthernet " reads "Te". */
export function shortPrefix(prefix: string): string {
  return prefix
    .trim()
    .replace(/^TenGigabitEthernet$/, "Te")
    .replace(/^GigabitEthernet$/, "Gi")
    .replace(/^FastEthernet$/, "Fa")
    .replace(/^sfp-sfpplus$/, "sfp+")
    .replace(/-$/, "");
}
