// What the device form and the subnet scan decide, apart from how they look.
import type { Device, Me } from "../api";
import type { Key } from "../i18n";
import type { SelectOption } from "./ui/Select";

export type DeviceFormValue = {
  tenant_id: number; ip: string; hostname: string; snmp_credential_id: number | null; snmp_port: number;
  parent_id: number | null; location: string; tags: string[]; disabled: boolean; api_credential_id: number | null;
};

type T = (k: Key) => string;

export function isIP(s: string): boolean {
  if (/^((25[0-5]|2[0-4]\d|1?\d?\d)(\.|$)){4}$/.test(s)) return !s.endsWith(".");
  if (!s.includes(":") || !/^[0-9a-f:.]+$/i.test(s)) return false;
  // The URL parser knows the IPv6 grammar.
  try {
    new URL(`http://[${s}]/`);
    return true;
  } catch {
    return false;
  }
}

/** Initial values from /devices/new?ip=&hostname=&tenant=&parent=; what is not valid is left out. */
export function prefillFromQuery(q: URLSearchParams): Partial<DeviceFormValue> {
  const out: Partial<DeviceFormValue> = {};
  const ip = q.get("ip")?.trim();
  const hostname = q.get("hostname")?.trim();
  const tenant = Number(q.get("tenant"));
  const parent = Number(q.get("parent"));
  if (ip && isIP(ip)) out.ip = ip;
  if (hostname) out.hostname = hostname;
  if (Number.isInteger(tenant) && tenant > 0) out.tenant_id = tenant;
  if (Number.isInteger(parent) && parent > 0) out.parent_id = parent;
  return out;
}

/** Why the device cannot be saved yet, or null when it can. */
export function saveBlockReason(v: Pick<DeviceFormValue, "tenant_id" | "ip">, t: T): string | null {
  if (!v.tenant_id) return t("add.reason.tenant");
  if (!v.ip.trim()) return t("add.reason.ip");
  return null;
}

/** Why the subnet scan cannot start yet, or null when it can. */
export function scanBlockReason(tenant: number, cidr: string, credentials: number[], t: T): string | null {
  if (!tenant) return t("add.reason.scanTenant");
  if (!cidr.trim()) return t("add.reason.scanCidr");
  if (!credentials.length) return t("add.reason.scanCred");
  return null;
}

/**
 * The devices that can be picked as parent, never `exclude` (the device being
 * edited). Only a platform admin may hang a device under another tenant's, so
 * only they see all tenants, grouped by name.
 */
export function parentOptions(
  devices: Pick<Device, "id" | "tenant_id" | "tenant_name" | "hostname" | "ip">[],
  me: Me | null,
  tenantId: number,
  exclude?: number,
): SelectOption<number | null>[] {
  const all = me?.user.role === "platform_admin";
  const list = devices.filter((d) => d.id !== exclude && (all || d.tenant_id === tenantId));
  list.sort((a, b) => a.tenant_name.localeCompare(b.tenant_name) || a.tenant_id - b.tenant_id || a.hostname.localeCompare(b.hostname));
  return list.map((d) => ({ value: d.id, label: `${d.hostname} (${d.ip})`, group: all ? d.tenant_name : undefined }));
}

/** Adds the comma separated tags of `text` to `tags`, without repeats. */
export function parseTags(tags: string[], text: string): string[] {
  return [...new Set([...tags, ...text.split(",").map((s) => s.trim()).filter(Boolean)])];
}
