// Typed client for the GNC NMS REST API (/api/v1).

export type Role = "platform_admin" | "noc" | "tenant_admin" | "tenant_viewer";
export type Status = "up" | "warning" | "down" | "flapping" | "unreachable" | "unknown";

export interface User {
  id: number; email: string; name: string; role: Role; tenant_id: number | null;
  locale: "id" | "en"; created_at: string; assigned_tenants: number[];
}
export interface Tenant { id: number; name: string; slug: string; down_after: number; created_at: string; sla_target: number }
export interface Me { user: User; tenants: Tenant[]; can_edit: boolean; can_ack: boolean }

export interface Device {
  id: number; tenant_id: number; tenant_name: string; hostname: string; ip: string;
  snmp_credential_id: number | null; snmp_port: number; parent_id: number | null;
  /** The parent belongs to a customer the caller may not see; parent_id is then null. */
  parent_outside_scope: boolean;
  vendor: string; os: string; model: string; version: string; serial: string;
  sys_name: string; sys_descr: string; sys_object_id: string; location: string;
  status: Status; status_reason: string; last_polled_at: string | null; last_poll_ms: number;
  uptime_s: number; icmp_rtt_ms: number; icmp_loss: number; disabled: boolean; tags: string[]; created_at: string;
  api_credential_id: number | null; api_cert_sha256: string;
}
export interface Port {
  id: number; tenant_id: number; device_id: number; if_index: number; name: string; alias: string; descr: string;
  type: number; speed_bps: number; admin_status: number; oper_status: number; mac: string;
  in_bps: number; out_bps: number; last_change_at: string | null; updated_at: string; device_name: string;
}
export interface Sensor { id: number; device_id: number; kind: string; idx: string; descr: string; unit: string; value: number; updated_at: string }
export interface Event { id: number; tenant_id: number; device_id: number | null; kind: string; message: string; created_at: string; device_name: string | null }
export interface Alert {
  /** The rule's kind, and the port, sensor or pool the alert is about ("" when none). */
  kind: string; target: string;
  id: number; tenant_id: number; rule_id: number | null; device_id: number | null; port_id: number | null;
  subject: string; state: "firing" | "acknowledged" | "resolved"; severity: Severity; title: string; details: string;
  started_at: string; acked_at: string | null; resolved_at: string | null; device_name: string | null;
  tenant_name: string; acked_by_email: string | null; acked_by_name: string | null;
  /** Open device_down alerts: unreachable devices behind the down one, and how many of them the caller may not see. */
  held_devices: { id: number; hostname: string }[]; held_hidden: number;
}
/** GET /search: at most 8 per group; tenants are filled for GNC staff only. */
export interface SearchResult {
  devices: { id: number; hostname: string; ip: string; status: Status; tenant_name: string; location: string }[];
  clients: { id: number; device_id: number; mac: string; ip: string; name: string; device_name: string }[];
  tenants: { id: number; name: string }[];
}
export type Severity = "info" | "warning" | "critical";
export interface RuleParams {
  threshold: number; for_seconds: number; ports?: number[];
  /** poller_value: poller key, field, comparison, and the label compared instead of threshold for enum fields. */
  poller?: string; field?: string; op?: string; value?: string;
}
export interface Rule {
  id: number; tenant_id: number; name: string; kind: string; params: RuleParams; severity: Severity;
  scope: { device_ids?: number[]; tags?: string[] }; enabled: boolean; created_at: string;
  /** Key of the ready-made rule this rule was switched on from. */
  template?: string;
}
/** A ready-made alert rule from a poller pack (GET /rules/templates). */
export interface RuleTemplate {
  key: string; name: string; poller: string; poller_name: string; params: RuleParams; severity: Severity;
  rule_id?: number; enabled: boolean;
}
export type ChannelKind = "telegram" | "whatsapp_cloud" | "whatsapp_gateway" | "email" | "webhook";
export interface Channel { id: number; tenant_id: number; kind: ChannelKind; name: string; enabled: boolean; created_at: string }
export interface Credential { id: number; tenant_id: number; name: string; version: string; created_at: string }
export interface APICredential {
  id: number; tenant_id: number; name: string; kind: "routeros"; port: number; tls_mode: "tls_pinned" | "plain"; created_at: string;
}
export type ClientSource = "dhcp" | "hotspot" | "wireless" | "capsman";
export interface Client {
  id: number; tenant_id: number; device_id: number; source: ClientSource; mac: string; ip: string; name: string;
  detail: Record<string, unknown>; expires_at: string | null; first_seen: string; last_seen: string; connected: boolean;
  device_name: string; tenant_name: string;
}
export interface ClientSourceState { source: ClientSource; last_run_at: string; last_ok_at: string | null; last_error: string }
export interface ClientPool { name: string; used: number; size: number; percent: number }
export interface DeviceClients { clients: Client[]; sources: ClientSourceState[]; pools: ClientPool[]; truncated: boolean }
export interface ClientSearch { clients: Client[]; truncated: boolean }
export interface DiscoveryJob {
  id: number; tenant_id: number; cidr: string; credential_ids: number[];
  status: "pending" | "running" | "done" | "failed"; found: number; created: number; error: string;
  created_at: string; finished_at: string | null;
}
/** GET /devices/{id}/thresholds: the lowest threshold in percent (°C for temp_high) of each rule kind that applies. */
export type Thresholds = Partial<Record<"if_util_high" | "cpu_high" | "mem_high" | "temp_high", number>>;
export interface Series { label: string; points: [number, number][] }

// Custom SNMP pollers (staff) and what customers see of them.
export type PollerKind = "scalar" | "table";
export type FieldType = "gauge" | "counter" | "text" | "enum" | "ip" | "mac" | "timeticks" | "seconds";
export interface PollerField {
  name: string; type: FieldType; oid?: string; unit?: string; enum?: Record<string, string>;
  formula?: string; mib?: string; hidden?: boolean; index?: string;
}
export interface PollerDefinition {
  table?: string; fields: PollerField[]; label?: string; graph?: string[]; count?: boolean; max_rows?: number; feeds_clients?: string;
}
export interface PollerScope {
  all?: boolean; vendors?: string[]; models?: string[]; os?: string[]; tags?: string[]; device_ids?: number[]; exclude_tenants?: number[];
}
export interface Poller {
  id: number; tenant_id: number | null; key: string; name: string; kind: PollerKind; definition: PollerDefinition;
  scope: PollerScope; interval_seconds: number; enabled: boolean; builtin: boolean; pack_version: number;
  created_by: number | null; updated_by: number | null; created_at: string; updated_at: string;
  /** Staff list only: active devices in the caller's scope it runs on, and those whose last run failed. */
  assigned?: number; errors?: number;
  /** Staff list only: the caller may change, switch or delete it. */
  editable?: boolean;
}
export interface DeviceField { name: string; type: FieldType; unit: string; graph: boolean; enum_labels?: string[] }
export interface DevicePoller { key: string; name: string; kind: PollerKind; label: string; count: boolean; fields: DeviceField[] }
export interface PollerRow { idx: string; values: Record<string, unknown> }
export interface PollerRowsView extends DevicePoller {
  rows: PollerRow[]; updated_at: string | null; limited: boolean; error: string;
}
export interface WalkRow { oid: string; name: string; type: string; value: string }
export interface WalkResult { rows: WalkRow[]; truncated: boolean; duration_ms: number }
export interface TestResult { rows: PollerRow[]; truncated: boolean; errors: Record<string, string>; duration_ms: number }
export interface Mib { id: number; module: string; filename: string; size: number; uploaded_by: number | null; uploaded_at: string }
export interface Dashboard { devices: Record<string, number>; alerts: Record<string, number>; top_ports: Port[]; busiest_ports: Port[]; events: Event[];
  /** The current month over the scope; absent for an empty scope. target is set only for exactly one customer. */
  availability?: { month: string; achieved: number | null; target: number | null; below: number };
}

// Capacity forecasts (GET /forecasts).
export type ForecastKind = "pool" | "port" | "memory";
export interface Forecast {
  id: number; tenant_id: number; tenant_name: string; device_id: number; hostname: string;
  kind: ForecastKind; subject: string;
  /** The pool or port name; empty for memory. */
  label: string;
  current: number; slope_per_day: number; threshold: number; crosses_at: string; r2: number;
  /** The fitted value at points[0]. */
  intercept: number;
  /** 30 daily maxima, the last one today; null for a day without data. */
  points: (number | null)[];
  computed_at: string;
}
/**
 * timezone is the server's: count days and format dates in it. computed_at is
 * the oldest last successful run behind the answer, null when a customer in it
 * was never computed; stale marks a result that is missing, old or followed by a
 * failed run.
 */
export interface Forecasts { timezone: string; computed_at: string | null; stale: boolean; items: Forecast[] }

// Availability reports (GET /availability). Durations are in seconds.
export interface Day {
  date: string; up: number; down: number; unreach: number; pct: number | null;
  state: "ok" | "minor" | "breach" | "none";
}
export interface DeviceMonth {
  /** Null once the device is deleted; the hostname is kept. */
  device_id: number | null;
  hostname: string; days: Day[]; achieved: number | null; down_s: number; unreach_s: number;
}
export interface TenantMonth {
  tenant_id: number; name: string; target: number; days: Day[]; achieved: number | null;
  /** The time at least one device was down or unreachable; down_s and unreach_s are device time. */
  outage_s: number; down_s: number; unreach_s: number;
  /** "YYYY-MM-DD" when the month is only partly covered. */
  data_from: string | null;
}
export interface Incident {
  hostname: string; status: "down" | "unreachable"; reason: string;
  started_at: string; ended_at: string | null; duration_s: number; clipped: boolean;
}
export interface Availability { month: string; timezone: string; tenants: TenantMonth[] }
export interface TenantAvailability {
  month: string; timezone: string; tenant: TenantMonth; devices: DeviceMonth[]; incidents: Incident[];
}

/** GET /topology: the map of the caller's view and its saved positions. */
export interface TopologyNode {
  /** "d:<deviceId>", "ext:gnc" for whatever is outside the caller's scope, or "u:<key>" for an unmonitored neighbour. */
  id: string; device_id?: number; name: string; ip: string; status: string; reason: string; vendor: string;
  model: string; tenant_id: number; tenant_name: string; site: string; rtt_ms: number; external: boolean;
  /** A neighbour no monitored device matches: no device_id and no status, and tenant_id is 0. */
  unmonitored: boolean;
}
export interface TopologySite { key: string; label: string; tenant_id: number }
export interface TopologyEdge {
  /** For a parent link, from is the parent; for a physical one, the reporting side. */
  id: string; from: string; to: string; kind: "parent" | "lldp" | "cdp" | "mndp"; from_port: string; to_port: string;
  status: "up" | "down" | "stale"; util: number | null; speed_bps: number; in_bps: number; out_bps: number;
  /** A physical link that replaces a parent link. */
  parent: boolean;
}
/** One entry of GET /devices/{id}/neighbors. */
export interface Neighbor {
  id: number; protocol: string; protocols: string[]; local_port: string; local_port_id: number | null;
  remote_name: string; remote_device_id: number | null; remote_outside_scope: boolean; remote_status: string;
  remote_port: string; remote_mgmt_ip: string; remote_platform: string; remote_chassis_id: string;
  last_seen: string; missing: boolean; direction: "out" | "in";
  /** Only when the caller may add the device. */
  monitor_url?: string;
}
export interface Topology {
  nodes: TopologyNode[]; edges: TopologyEdge[]; sites: TopologySite[];
  positions: Record<string, [number, number]>; layout_key: string; can_edit_layout: boolean;
}

export class ApiError extends Error {
  /** fields maps a form path ("definition.fields[1].oid") to its error, when the server sent them. */
  constructor(public status: number, message: string, public fields?: Record<string, string>) {
    super(message);
  }
}

let onUnauthorized: () => void = () => {};
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api/v1${path}`, {
      method,
      credentials: "same-origin",
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, "network");
  }
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) {
    if (res.status === 401 && path !== "/auth/login") onUnauthorized();
    throw new ApiError(res.status, (data && data.error) || res.statusText, (data && data.fields) || undefined);
  }
  return data as T;
}

export const api = {
  get: <T,>(p: string) => request<T>("GET", p),
  post: <T,>(p: string, b?: unknown) => request<T>("POST", p, b ?? {}),
  patch: <T,>(p: string, b: unknown) => request<T>("PATCH", p, b),
  put: <T,>(p: string, b: unknown) => request<T>("PUT", p, b),
  del: <T,>(p: string) => request<T>("DELETE", p),
};

export function qs(params: Record<string, string | number | undefined | null>): string {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== null && v !== "" && v !== 0) u.set(k, String(v));
  const s = u.toString();
  return s ? `?${s}` : "";
}
