// Pure data shaping for the NOC screen, kept free of React and the DOM so it
// can be tested with node --test.
import type { Alert, Device, Tenant } from "../api";
import { fmtDuration } from "../format.ts";

export const ROTATE_MS = 30_000;

export type Rotation = { screen: number; paused: boolean; total: number };
export type NocQuery = { pinned?: number; rotate: boolean; tenant?: number };

/** The screens of this stage: the summary, the map and availability per customer. */
export const SCREENS = 3;

/** parseNocQuery reads ?layar= (pin a screen), ?putar=0 and ?pelanggan=; anything else is ignored. */
export function parseNocQuery(q: string): NocQuery {
  const p = new URLSearchParams(q);
  const num = (k: string) => {
    const n = Number(p.get(k));
    return Number.isInteger(n) && n > 0 ? n : undefined;
  };
  const out: NocQuery = { rotate: p.get("putar") !== "0" };
  const pinned = num("layar");
  if (pinned && pinned <= SCREENS) out.pinned = pinned;
  const tenant = num("pelanggan");
  if (tenant) out.tenant = tenant;
  return out;
}

/** A pinned screen is a rotation that starts there and stands still. */
export function startRotation(q: NocQuery, total: number): Rotation {
  return { screen: q.pinned ?? 1, paused: q.pinned !== undefined || !q.rotate, total };
}

/**
 * nextScreen advances to the following screen once the current one has been
 * shown for ROTATE_MS. `now` is that age in milliseconds. Returns r itself
 * when nothing changes.
 */
export function nextScreen(r: Rotation, now: number): Rotation {
  if (r.paused || now < ROTATE_MS) return r;
  return { ...r, screen: (r.screen % r.total) + 1 };
}

const SEVERITY_RANK: Record<Alert["severity"], number> = { critical: 0, warning: 1, info: 2 };

/**
 * wallOrder lists the open alerts for the wall: the most severe first, then
 * unacknowledged, then the newest. Rows that do not fit are hidden, so what
 * must be seen (and a new alert's flash) has to be near the top.
 */
export function wallOrder(alerts: Alert[]): Alert[] {
  return alerts
    .filter((a) => a.state !== "resolved")
    .sort(
      (a, b) =>
        SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity] ||
        Number(a.state === "acknowledged") - Number(b.state === "acknowledged") ||
        Date.parse(b.started_at) - Date.parse(a.started_at),
    );
}

export type Tile = { id: number; name: string; devices: Device[]; counts: Record<Device["status"], number> };

/** The order of the states in a tile: the worst first. */
export const STATUS_ORDER: Device["status"][] = ["down", "unreachable", "warning", "flapping", "unknown", "up"];

/**
 * orderTiles groups the devices by customer: customers with a device down
 * first, then those with a warning or an unreachable device, then by name.
 * A customer without devices has no tile.
 */
export function orderTiles(tenants: Pick<Tenant, "id" | "name">[], devices: Device[]): Tile[] {
  const byTenant = new Map<number, Device[]>();
  for (const d of devices) {
    const list = byTenant.get(d.tenant_id);
    if (list) list.push(d);
    else byTenant.set(d.tenant_id, [d]);
  }
  const rank = (t: Tile) => (t.counts.down ? 0 : t.counts.warning || t.counts.unreachable || t.counts.flapping ? 1 : 2);
  return tenants
    .flatMap((t) => {
      const own = byTenant.get(t.id);
      if (!own) return [];
      const counts = { down: 0, unreachable: 0, warning: 0, flapping: 0, unknown: 0, up: 0 };
      for (const d of own) counts[d.status]++;
      own.sort((a, b) => STATUS_ORDER.indexOf(a.status) - STATUS_ORDER.indexOf(b.status) || a.hostname.localeCompare(b.hostname));
      return [{ id: t.id, name: t.name, devices: own, counts }];
    })
    .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

/** One cell per device stays readable up to 200; above that a tile shows the shares. */
export function tileMode(deviceCount: number): "cells" | "bar" {
  return deviceCount > 200 ? "bar" : "cells";
}

/** fmtTimer writes a running age as h:mm:ss, and in days and hours from 24 h on. */
export function fmtTimer(seconds: number, t: Parameters<typeof fmtDuration>[1]): string {
  const s = Math.max(0, Math.floor(seconds));
  if (s >= 86_400) return fmtDuration(s, t);
  const two = (n: number) => String(n).padStart(2, "0");
  return `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}`;
}
