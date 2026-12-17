// Typed client for the GNC NMS REST API (/api/v1).

export type Role = "platform_admin" | "noc" | "tenant_admin" | "tenant_viewer";
export type Status = "up" | "warning" | "down" | "flapping" | "unreachable" | "unknown";

export interface User {
  id: number; email: string; name: string; role: Role; tenant_id: number | null;
  locale: "id" | "en"; created_at: string; assigned_tenants: number[];
}
export interface Tenant { id: number; name: string; slug: string; down_after: number; created_at: string }
export interface Me { user: User; tenants: Tenant[]; can_edit: boolean; can_ack: boolean }

export interface Device {
  id: number; tenant_id: number; tenant_name: string; hostname: string; ip: string;
  snmp_credential_id: number | null; snmp_port: number; parent_id: number | null;
  vendor: string; os: string; model: string; version: string; serial: string;
  sys_name: string; sys_descr: string; sys_object_id: string; location: string;
  status: Status; status_reason: string; last_polled_at: string | null; last_poll_ms: number;
  uptime_s: number; icmp_rtt_ms: number; icmp_loss: number; disabled: boolean; tags: string[]; created_at: string;
}
export interface Port {
  id: number; tenant_id: number; device_id: number; if_index: number; name: string; alias: string; descr: string;
  type: number; speed_bps: number; admin_status: number; oper_status: number; mac: string;
  in_bps: number; out_bps: number; last_change_at: string | null; updated_at: string; device_name: string;
}
export interface Sensor { id: number; device_id: number; kind: string; idx: string; descr: string; unit: string; value: number; updated_at: string }
export interface Event { id: number; tenant_id: number; device_id: number | null; kind: string; message: string; created_at: string; device_name: string | null }
export interface Alert {
  id: number; tenant_id: number; rule_id: number | null; device_id: number | null; port_id: number | null;
  subject: string; state: "firing" | "acknowledged" | "resolved"; severity: Severity; title: string; details: string;
  started_at: string; acked_at: string | null; resolved_at: string | null; device_name: string | null;
  tenant_name: string; acked_by_email: string | null;
}
export type Severity = "info" | "warning" | "critical";
export interface RuleParams { threshold: number; for_seconds: number; ports?: number[] }
export interface Rule {
  id: number; tenant_id: number; name: string; kind: string; params: RuleParams; severity: Severity;
  scope: { device_ids?: number[]; tags?: string[] }; enabled: boolean; created_at: string;
}
export type ChannelKind = "telegram" | "whatsapp_cloud" | "whatsapp_gateway" | "email" | "webhook";
export interface Channel { id: number; tenant_id: number; kind: ChannelKind; name: string; enabled: boolean; created_at: string }
export interface Credential { id: number; tenant_id: number; name: string; version: string; created_at: string }
export interface DiscoveryJob {
  id: number; tenant_id: number; cidr: string; credential_ids: number[];
  status: "pending" | "running" | "done" | "failed"; found: number; created: number; error: string;
  created_at: string; finished_at: string | null;
}
export interface Series { label: string; points: [number, number][] }
export interface Dashboard { devices: Record<string, number>; alerts: Record<string, number>; top_ports: Port[]; events: Event[] }

export class ApiError extends Error {
  constructor(public status: number, message: string) {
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
    throw new ApiError(res.status, (data && data.error) || res.statusText);
  }
  return data as T;
}

export const api = {
  get: <T,>(p: string) => request<T>("GET", p),
  post: <T,>(p: string, b?: unknown) => request<T>("POST", p, b ?? {}),
  patch: <T,>(p: string, b: unknown) => request<T>("PATCH", p, b),
  del: <T,>(p: string) => request<T>("DELETE", p),
};

export function qs(params: Record<string, string | number | undefined | null>): string {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== null && v !== "" && v !== 0) u.set(k, String(v));
  const s = u.toString();
  return s ? `?${s}` : "";
}
