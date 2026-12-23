// Pure data shaping for the dashboard, kept free of React and the DOM so it
// can be tested with node --test.
import type { Alert, Dashboard, Event, Severity, Status } from "../api";
import type { Key } from "../i18n";

/** Alert titles carry a leading emoji for Telegram/WhatsApp; the UI uses LEDs instead. */
export function plainTitle(s: string): string {
  return s.replace(/^[\p{Extended_Pictographic}\uFE0F\u200D\s]+/u, "");
}

export interface ActionRow {
  key: string;
  alert: Alert;
  title: string;
  /** Devices unreachable behind this alert's device: visible names, and a count of those outside the viewer's scope. */
  rootCause: { held: string[]; hidden: number } | null;
}

const SEVERITY_RANK: Record<Severity, number> = { critical: 0, warning: 1, info: 2 };

/**
 * needsAction lists the open alerts in the order to work on them: unacknowledged
 * first, then by severity, then the oldest.
 */
export function needsAction(alerts: Alert[]): ActionRow[] {
  return alerts
    .filter((a) => a.state !== "resolved")
    .sort(
      (a, b) =>
        Number(a.state === "acknowledged") - Number(b.state === "acknowledged") ||
        SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity] ||
        Date.parse(a.started_at) - Date.parse(b.started_at),
    )
    .map(toRow);
}

/** toRow is one alert as the alert lists draw it. */
export function toRow(a: Alert): ActionRow {
  return {
    key: `a${a.id}`,
    alert: a,
    title: plainTitle(a.title),
    rootCause: a.held_devices.length + a.held_hidden > 0 ? { held: a.held_devices.map((d) => d.hostname), hidden: a.held_hidden } : null,
  };
}

/**
 * mergeAlerts joins the open and the resolved answers, newest first. An alert
 * that resolved between the two requests is in both: the resolved copy wins.
 */
export function mergeAlerts(open: Alert[], resolved: Alert[]): Alert[] {
  const byId = new Map([...open, ...resolved].map((a) => [a.id, a]));
  return [...byId.values()].sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at) || b.id - a.id);
}

export type AlertTab = "active" | "acked" | "resolved";

const TAB_STATE: Record<AlertTab, Alert["state"]> = { active: "firing", acked: "acknowledged", resolved: "resolved" };

/** filterAlerts keeps the alerts of one tab whose title, device or customer contains q. */
export function filterAlerts(alerts: Alert[], tab: AlertTab, q: string): Alert[] {
  const needle = q.trim().toLowerCase();
  return alerts.filter(
    (a) => a.state === TAB_STATE[tab] && (!needle || [a.title, a.device_name, a.tenant_name].some((v) => v?.toLowerCase().includes(needle))),
  );
}

export interface StripItem {
  key: "down" | "unreachable" | "warning" | "up" | "alerts";
  label: Key;
  value: number;
  note?: { key: Key; vars?: Record<string, number> };
  status?: Status;
  href: string;
}

/** stripItems is the overview's status strip; each segment links to the list it counts. */
export function stripItems(d: Dashboard, alerts: Alert[]): StripItem[] {
  const devices = (status: "down" | "unreachable" | "warning" | "up", note?: Key): StripItem => ({
    key: status,
    label: `status.${status}`,
    value: d.devices[status] ?? 0,
    note: note && { key: note },
    status,
    href: `/devices?status=${status}`,
  });
  const open = Object.values(d.alerts).reduce((n, v) => n + v, 0);
  return [
    devices("down", "dash.strip.devices"),
    devices("unreachable", d.devices.unreachable ? "dash.strip.heldNote" : undefined),
    devices("warning", "dash.strip.devices"),
    devices("up", "dash.strip.devices"),
    {
      key: "alerts",
      label: "dash.strip.alerts",
      value: open,
      note: open ? { key: "dash.strip.ackedNote", vars: { acked: alerts.filter((a) => a.state === "acknowledged").length } } : undefined,
      href: "/alerts",
    },
  ];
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
