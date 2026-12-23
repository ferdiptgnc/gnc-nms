// Pure data shaping for the dashboard, kept free of React and the DOM so it
// can be tested with node --test.
import type { Alert, Dashboard, DeviceMonth, Event, Severity, Status, TenantMonth, Availability, Day, TenantAvailability } from "../api";
import type { Key } from "../i18n";
import { fmtPct, fmtTarget, monthName } from "./reportData.ts";

/** Alert titles carry a leading emoji for Telegram/WhatsApp; the UI uses LEDs instead. */
export function plainTitle(s: string): string {
  return s.replace(/^[\p{Extended_Pictographic}\uFE0F\u200D\s]+/u, "");
}

type T = (k: Key, vars?: Record<string, string | number>) => string;

/** Kinds that are whole without a port, sensor or pool. */
const DEVICE_KINDS = ["device_down", "cpu_high", "mem_high", "icmp_loss", "icmp_rtt_high"];
/** Kinds whose sentence names the target; ".none" is the sentence without one. */
const TARGET_KINDS = ["port_down", "temp_high", "if_util_high", "if_errors", "poller_value", "dhcp_pool_usage"];

function describe(kind: string, target: string, t: T): string | null {
  if (DEVICE_KINDS.includes(kind)) return t(`al.desc.${kind}` as Key);
  if (!TARGET_KINDS.includes(kind)) return null;
  if (!target) return t(`al.desc.${kind}.none` as Key);
  // A pool's label is "pool <name>"; the sentence already says pool.
  return t(`al.desc.${kind}` as Key, { target: kind === "dhcp_pool_usage" ? target.replace(/^pool /, "") : target });
}

/**
 * alertDescription says what an alert found, for a row that already names its
 * device. An unknown kind keeps the title without its "KIND: host (ip) — ".
 */
export function alertDescription(a: Alert, t: T): string {
  return describe(a.kind, a.target, t) ?? plainTitle(a.title).replace(/^[^:]+: .*?\([0-9a-fA-F.:]+\) — /, "");
}

/** The labels that the server writes in alert titles (internal/alerting/message.go). */
const TITLE_KIND: Record<string, string> = {
  DOWN: "device_down",
  "PORT DOWN": "port_down",
  "CPU TINGGI": "cpu_high",
  "MEMORI TINGGI": "mem_high",
  "SUHU TINGGI": "temp_high",
  "TRAFIK TINGGI": "if_util_high",
  "ERROR PORT": "if_errors",
  "PACKET LOSS": "icmp_loss",
  "LATENSI TINGGI": "icmp_rtt_high",
  "NILAI POLLER": "poller_value",
  "Pool DHCP penuh": "dhcp_pool_usage",
};

/**
 * eventText is a log line as the UI writes it. The log stores the titles that
 * were sent to the notification channels; those become sentences here.
 */
export function eventText(e: Pick<Event, "kind" | "message">, t: T): string {
  if (e.kind === "became_down") return t("al.desc.down");
  if (e.kind === "became_up") return t("al.desc.up");
  const message = plainTitle(e.message);
  const title = /^([^:]+): .*?\([0-9a-fA-F.:]+\)(?: — (.*))?$/.exec(message);
  if (!title) return message;
  const [, label, target = ""] = title;
  if (e.kind === "alert_resolved") return target ? t("al.recoveredTarget", { target }) : t("al.recovered");
  if (e.kind === "alert_fired") return describe(TITLE_KIND[label], target, t) ?? message;
  return message;
}

/** ackThen runs an acknowledgement and reloads, also after a refusal: the alert may have changed. */
export async function ackThen(post: () => Promise<unknown>, done: () => void, fail: (e: unknown) => void): Promise<boolean> {
  try {
    await post();
    return true;
  } catch (e) {
    fail(e);
    return false;
  } finally {
    done();
  }
}

export interface ActionRow {
  key: string;
  alert: Alert;
  /** What happened, without the device that the row names. */
  description: string;
  /** Devices unreachable behind this alert's device: visible names, and a count of those outside the viewer's scope. */
  rootCause: { held: string[]; hidden: number } | null;
}

const SEVERITY_RANK: Record<Severity, number> = { critical: 0, warning: 1, info: 2 };

/**
 * needsAction lists the open alerts in the order to work on them: unacknowledged
 * first, then by severity, then the oldest.
 */
export function needsAction(alerts: Alert[], t: T): ActionRow[] {
  return alerts
    .filter((a) => a.state !== "resolved")
    .sort(
      (a, b) =>
        Number(a.state === "acknowledged") - Number(b.state === "acknowledged") ||
        SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity] ||
        Date.parse(a.started_at) - Date.parse(b.started_at),
    )
    .map((a) => toRow(a, t));
}

/** toRow is one alert as the alert lists draw it. */
export function toRow(a: Alert, t: T): ActionRow {
  return {
    key: `a${a.id}`,
    alert: a,
    description: alertDescription(a, t),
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

/** filterAlerts keeps the alerts of one tab whose description, title, device or customer contains q. */
export function filterAlerts(alerts: Alert[], tab: AlertTab, q: string, t?: T): Alert[] {
  const needle = q.trim().toLowerCase();
  return alerts.filter(
    (a) =>
      a.state === TAB_STATE[tab] &&
      (!needle || [t && alertDescription(a, t), a.title, a.device_name, a.tenant_name].some((v) => v?.toLowerCase().includes(needle))),
  );
}

export interface StripItem {
  key: "down" | "unreachable" | "warning" | "up" | "alerts" | "availability";
  label: Key;
  labelVars?: Record<string, string>;
  value: number | string;
  note?: { key: Key; vars?: Record<string, string | number> };
  status?: Status;
  /** Set when one customer's achieved availability is below its target. */
  below?: { achieved: number; target: number };
  href: string;
}

/** stripItems is the overview's status strip; each segment links to the list it counts. */
export function stripItems(d: Dashboard, alerts: Alert[] | undefined, locale = "id"): StripItem[] {
  const devices = (status: "down" | "unreachable" | "warning" | "up", note?: Key): StripItem => ({
    key: status,
    label: `status.${status}`,
    value: d.devices[status] ?? 0,
    note: note && { key: note },
    status,
    href: `/devices?status=${status}`,
  });
  const open = Object.values(d.alerts).reduce((n, v) => n + v, 0);
  const items: StripItem[] = [
    devices("down", "dash.strip.devices"),
    devices("unreachable", d.devices.unreachable ? "dash.strip.heldNote" : "dash.strip.devices"),
    devices("warning", "dash.strip.devices"),
    devices("up", "dash.strip.devices"),
    {
      key: "alerts",
      label: "dash.strip.alerts",
      value: open,
      // Without the list there is no count: say nothing rather than zero.
      note: open && alerts ? { key: "dash.strip.ackedNote", vars: { acked: alerts.filter((a) => a.state === "acknowledged").length } } : undefined,
      href: "/alerts",
    },
  ];
  const a = d.availability;
  if (a) {
    items.push({
      key: "availability",
      label: "dash.strip.availability",
      labelVars: { month: monthName(a.month, locale) },
      value: fmtPct(a.achieved, a.target ?? 100),
      // One customer has a target; several are counted against their own.
      note:
        a.target !== null
          ? { key: "dash.strip.target", vars: { target: fmtTarget(a.target) } }
          : a.achieved !== null
            ? { key: "dash.strip.below", vars: { n: a.below } }
            : undefined,
      below: a.target !== null && a.achieved !== null && a.achieved < a.target ? { achieved: a.achieved, target: a.target } : undefined,
      href: "/reports?tab=availability",
    });
  }
  return items;
}

/** The n lowest availabilities of the month, worst first; no data goes last, ties keep their order. */
function worst<T extends { achieved: number | null }>(list: T[], n: number): T[] {
  const rank = (x: T) => x.achieved ?? Number.MAX_VALUE;
  return [...list].sort((a, b) => rank(a) - rank(b)).slice(0, n);
}

export function worstTenants(list: TenantMonth[], n = 4): TenantMonth[] {
  return worst(list, n);
}

export function worstDevices(list: DeviceMonth[], n = 4): DeviceMonth[] {
  return worst(list, n);
}

export interface AvailabilityRow {
  key: string | number;
  name: string;
  /** null for a deleted device, which has no page. */
  to: string | null;
  days: Day[];
  achieved: number | null;
  target: number;
  /** null where nothing was monitored: there is nothing to judge. */
  below: boolean | null;
  /** Seconds of outage, null where nothing was monitored. */
  outage: number | null;
}

/**
 * availabilityRows are the panel's rows: the worst customers, or one customer's
 * worst devices. A customer's outage is the time any device was out; a device's
 * is its own down and unreachable time.
 */
export function availabilityRows(data: Availability | TenantAvailability): AvailabilityRow[] {
  const judged = (achieved: number | null, target: number, outage: number) => ({
    achieved,
    target,
    below: achieved === null ? null : achieved < target,
    outage: achieved === null ? null : outage,
  });
  if ("devices" in data) {
    return worstDevices(data.devices).map((d) => ({
      key: d.device_id ?? `deleted-${d.hostname}`,
      name: d.hostname,
      to: d.device_id === null ? null : `/devices/${d.device_id}`,
      days: d.days,
      ...judged(d.achieved, data.tenant.target, d.down_s + d.unreach_s),
    }));
  }
  return worstTenants(data.tenants).map((x) => ({
    key: x.tenant_id,
    name: x.name,
    to: `/reports?tab=availability&tenant=${x.tenant_id}`,
    days: x.days,
    ...judged(x.achieved, x.target, x.outage_s),
  }));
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
