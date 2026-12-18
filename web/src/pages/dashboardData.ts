// Pure data shaping for the dashboard, kept free of React and the DOM so it
// can be tested with node --test.
import type { Alert, Device, Event, Severity, Status } from "../api";

/** Alert titles carry a leading emoji for Telegram/WhatsApp; the UI uses LEDs instead. */
export function plainTitle(s: string): string {
  return s.replace(/^[\p{Extended_Pictographic}\uFE0F\u200D\s]+/u, "");
}

const byName = (a: string, b: string) => a.localeCompare(b, "id", { numeric: true, sensitivity: "base" });

export interface Site {
  key: string;
  tenantId: number;
  tenantName: string;
  location: string;
  /** Every device of the site, in fixed hostname order (status never reorders them). */
  ports: Device[];
  up: number;
  /** Monitored devices: disabled ones are shown as ports but not counted. */
  total: number;
}

/** rackSites groups devices into one faceplate per tenant and location. */
export function rackSites(devices: Device[]): Site[] {
  const sites = new Map<string, Site>();
  for (const d of devices) {
    const location = d.location.trim();
    const key = `${d.tenant_id}|${location.toLowerCase()}`;
    let s = sites.get(key);
    if (!s) {
      s = { key, tenantId: d.tenant_id, tenantName: d.tenant_name, location, ports: [], up: 0, total: 0 };
      sites.set(key, s);
    }
    s.ports.push(d);
    if (!d.disabled) {
      s.total++;
      if (d.status === "up") s.up++;
    }
  }
  const out = Array.from(sites.values());
  for (const s of out) s.ports.sort((a, b) => byName(a.hostname, b.hostname));
  return out.sort((a, b) => byName(a.tenantName, b.tenantName) || byName(a.location, b.location));
}

export interface ActionRow {
  key: string;
  device: Device | null;
  alert: Alert | null;
  title: string;
  rank: number;
}

const STATUS_RANK: Partial<Record<Status, number>> = { down: 0, unreachable: 1, flapping: 2, warning: 3 };
const SEVERITY_RANK: Record<Severity, number> = { critical: 5, warning: 6, info: 7 };

/**
 * needsAction lists what an operator should look at, once per device:
 * devices that are not up (with their open alert merged in), then alerts on
 * healthy devices or on no device. Devices never polled or disabled are left
 * to the rack.
 */
export function needsAction(alerts: Alert[], devices: Device[]): ActionRow[] {
  const byDevice = new Map<number, Alert>();
  const loose: Alert[] = [];
  for (const a of alerts) {
    if (a.device_id == null) {
      loose.push(a);
      continue;
    }
    const cur = byDevice.get(a.device_id);
    if (!cur || SEVERITY_RANK[a.severity] < SEVERITY_RANK[cur.severity]) byDevice.set(a.device_id, a);
  }
  const rows: ActionRow[] = [];
  const known = new Set<number>();
  for (const d of devices) {
    known.add(d.id);
    const alert = byDevice.get(d.id) ?? null;
    if (d.disabled) continue;
    const rank = STATUS_RANK[d.status];
    if (rank !== undefined) {
      rows.push({ key: `d${d.id}`, device: d, alert, title: alert ? plainTitle(alert.title) : d.hostname, rank });
    } else if (alert) {
      rows.push({ key: `a${alert.id}`, device: d, alert, title: plainTitle(alert.title), rank: SEVERITY_RANK[alert.severity] });
    }
  }
  for (const [deviceId, a] of byDevice) {
    if (!known.has(deviceId)) loose.push(a);
  }
  for (const a of loose) rows.push({ key: `a${a.id}`, device: null, alert: a, title: plainTitle(a.title), rank: SEVERITY_RANK[a.severity] });
  return rows.sort((a, b) => a.rank - b.rank || byName(a.device?.hostname ?? a.title, b.device?.hostname ?? b.title));
}

export interface EventGroup {
  key: string;
  at: string;
  kind: string;
  message: string;
  devices: { id: number; name: string }[];
}

/**
 * groupEvents folds consecutive events with the same kind and message that
 * happened within `windowSec` of the newest one into a single log line, so
 * "5 devices rebooted" reads as one event. Events come newest first.
 */
export function groupEvents(events: Event[], windowSec = 120): EventGroup[] {
  const out: EventGroup[] = [];
  for (const e of events) {
    const last = out[out.length - 1];
    const close = last && Math.abs(Date.parse(last.at) - Date.parse(e.created_at)) <= windowSec * 1000;
    const g = last && close && last.kind === e.kind && last.message === e.message ? last : null;
    const target = g ?? { key: `e${e.id}`, at: e.created_at, kind: e.kind, message: e.message, devices: [] };
    if (!g) out.push(target);
    if (e.device_id != null && !target.devices.some((d) => d.id === e.device_id)) {
      target.devices.push({ id: e.device_id, name: e.device_name ?? `#${e.device_id}` });
    }
  }
  return out;
}

const EVENT_LED: Record<string, Status> = {
  became_down: "down",
  unreachable: "unreachable",
  became_warning: "warning",
  flapping_start: "flapping",
  became_up: "up",
  flapping_end: "up",
  alert_resolved: "up",
  alert_fired: "warning",
  notify_failed: "warning",
};

/** eventLed is the LED shown beside a log line: the state the event moved the device into. */
export function eventLed(kind: string): Status {
  return EVENT_LED[kind] ?? "unknown";
}
