// Pure helpers for the poller form: a flat, editable draft and the API
// payload it becomes. Kept free of React so node --test can run them.
import type { DeviceField, DevicePoller, FieldType, Poller, PollerKind, PollerScope, RuleParams, RuleTemplate } from "../api";
import type { Key } from "../i18n/id";

export const FIELD_TYPES: FieldType[] = ["gauge", "counter", "text", "enum", "ip", "mac", "timeticks", "seconds"];

/** The server's limits (internal/custompoll/definition.go), so the form refuses what the server would. */
export const LIMITS = { intervalMin: 60, intervalMax: 86400, maxRows: 5000 };

export interface FieldDraft {
  name: string; oid: string; type: FieldType; unit: string;
  /** Enum values, one "raw = label" per line. */
  enumText: string;
  formula: string; mib: string; hidden: boolean; graph: boolean;
  /** Row index range such as "1-6"; empty for OID fields. */
  index: string;
}

export interface ScopeDraft {
  all: boolean;
  /** Comma-separated lists as typed. */
  vendors: string; models: string; os: string; tags: string;
  device_ids: number[]; exclude_tenants: number[];
}

export interface PollerDraft {
  key: string; name: string; kind: PollerKind; table: string; label: string; count: boolean;
  max_rows: number; interval_seconds: number; enabled: boolean;
  fields: FieldDraft[]; scope: ScopeDraft;
}

export function emptyField(): FieldDraft {
  return { name: "", oid: "", type: "gauge", unit: "", enumText: "", formula: "", mib: "", hidden: false, graph: false, index: "" };
}

/** emptyDraft matches the server defaults: 300 s for tables, 60 s for scalars, 2000 rows. */
export function emptyDraft(kind: PollerKind): PollerDraft {
  return {
    key: "", name: "", kind, table: "", label: "", count: false, max_rows: 2000,
    interval_seconds: kind === "table" ? 300 : 60, enabled: true, fields: [emptyField()],
    scope: { all: false, vendors: "", models: "", os: "", tags: "", device_ids: [], exclude_tenants: [] },
  };
}

const list = (s: string) => s.split(",").map((x) => x.trim()).filter(Boolean);

function byRaw(a: string, b: string): number {
  const x = Number(a), y = Number(b);
  return Number.isFinite(x) && Number.isFinite(y) ? x - y : a.localeCompare(b);
}

/** parseEnum reads "1 = up" lines (also "1=up" or "1: up"); blank lines are skipped. */
export function parseEnum(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const m = line.match(/^\s*([^=:]+?)\s*[=:]\s*(.+?)\s*$/);
    if (m) out[m[1]] = m[2];
  }
  return out;
}

export function formatEnum(m: Record<string, string> | undefined): string {
  return Object.keys(m ?? {}).sort(byRaw).map((k) => `${k} = ${m![k]}`).join("\n");
}

/** prune drops undefined, false, empty strings and empty arrays so the payload stays minimal. */
function prune<T extends object>(o: T): T {
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(o)) {
    if (v === undefined || v === false || v === "" || (Array.isArray(v) && v.length === 0)) continue;
    out[k] = v;
  }
  return out as T;
}

export function toPayload(d: PollerDraft): Partial<Poller> {
  const table = d.kind === "table";
  const fields = d.fields.map((f) => {
    const formula = f.formula.trim();
    const index = table ? f.index.trim() : ""; // scalars have no row index, and the form hides it
    const en = f.type === "enum" ? parseEnum(f.enumText) : {};
    return prune({
      name: f.name.trim(), type: f.type, oid: formula || index ? undefined : f.oid.trim(), unit: f.unit.trim(),
      enum: Object.keys(en).length ? en : undefined, formula, mib: f.mib.trim(), hidden: f.hidden, index,
    });
  });
  const scope = prune({
    all: d.scope.all, vendors: list(d.scope.vendors), models: list(d.scope.models), os: list(d.scope.os), tags: list(d.scope.tags),
    device_ids: d.scope.device_ids, exclude_tenants: d.scope.exclude_tenants,
  });
  return {
    key: d.key.trim(), name: d.name.trim(), kind: d.kind, interval_seconds: d.interval_seconds, enabled: d.enabled,
    definition: prune({
      table: table ? d.table.trim() : undefined, fields, label: table ? d.label : undefined,
      graph: d.fields.filter((f) => f.graph).map((f) => f.name.trim()),
      count: table && d.count, max_rows: table ? d.max_rows : undefined,
    }),
    scope,
  };
}

export function fromPoller(p: Partial<Poller>): PollerDraft {
  const def = p.definition ?? { fields: [] };
  const s: PollerScope = p.scope ?? {};
  const kind = p.kind ?? "scalar";
  const base = emptyDraft(kind);
  return {
    key: p.key ?? "", name: p.name ?? "", kind, table: def.table ?? "", label: def.label ?? "", count: !!def.count,
    max_rows: def.max_rows ?? base.max_rows, interval_seconds: p.interval_seconds ?? base.interval_seconds, enabled: !!p.enabled,
    fields: def.fields.map((f) => ({
      name: f.name, oid: f.oid ?? "", type: f.type, unit: f.unit ?? "", enumText: formatEnum(f.enum), formula: f.formula ?? "",
      mib: f.mib ?? "", hidden: !!f.hidden, graph: (def.graph ?? []).includes(f.name), index: f.index ?? "",
    })),
    scope: {
      all: !!s.all, vendors: (s.vendors ?? []).join(", "), models: (s.models ?? []).join(", "), os: (s.os ?? []).join(", "), tags: (s.tags ?? []).join(", "),
      device_ids: s.device_ids ?? [], exclude_tenants: s.exclude_tenants ?? [],
    },
  };
}

/**
 * hideField sets whether field i is hidden from customers. A hidden field is
 * never graphed and never names a row, since both show to customers.
 */
export function hideField(d: PollerDraft, i: number, hidden: boolean): PollerDraft {
  const f = d.fields[i];
  return {
    ...d,
    label: hidden && d.label === f.name.trim() ? "" : d.label,
    fields: d.fields.map((g, j) => (j === i ? { ...g, hidden, graph: hidden ? false : g.graph } : g)),
  };
}

/** fieldError returns the server's message for one form path, if any. */
export function fieldError(errors: Record<string, string> | undefined, path: string): string | undefined {
  return errors?.[path];
}

type T = (k: Key, vars?: Record<string, string | number>) => string;

/** scopeSummary describes in a few words where a poller runs. */
export function scopeSummary(s: PollerScope, t: T): string {
  const parts: string[] = [];
  if (s.all) parts.push(t("po.scopeAll"));
  if (s.vendors?.length) parts.push(t("po.scopeVendors", { list: s.vendors.join(", ") }));
  if (s.models?.length) parts.push(t("po.scopeModels", { list: s.models.join(", ") }));
  if (s.os?.length) parts.push(t("po.scopeOS", { list: s.os.join(", ") }));
  if (s.tags?.length) parts.push(t("po.scopeTags", { list: s.tags.join(", ") }));
  if (s.device_ids?.length) parts.push(t("po.scopeDevices", { n: s.device_ids.length }));
  if (!parts.length) return t("po.scopeNone");
  if (s.exclude_tenants?.length) parts.push(t("po.scopeExcept", { n: s.exclude_tenants.length }));
  return parts.join(", ");
}

/**
 * pollerSource is the list's Sumber column: a table poller's column count,
 * or a single-value poller's first polled object by MIB name where the form
 * stored one, else by OID, with how many more it polls.
 */
export function pollerSource(p: Pick<Poller, "kind" | "definition">, t: T): { text: string; mono: boolean } {
  const fields = p.definition.fields ?? [];
  if (p.kind === "table") return { text: t("po.tableCols", { n: fields.length }), mono: false };
  const polled = fields.filter((f) => f.oid);
  if (!polled.length) return { text: "", mono: true };
  const first = polled[0].mib || polled[0].oid!;
  return { text: polled.length > 1 ? `${first} +${polled.length - 1}` : first, mono: true };
}

/**
 * pollerAccess says what the list and form offer. A built-in definition is
 * never changed; editable (from the server) is false where the caller's role
 * may not touch the poller's scope, and a poller without the flag (a create
 * or copy answer) is the caller's own.
 */
export function pollerAccess(p: Pick<Poller, "builtin" | "editable">): { edit: boolean; toggle: boolean; remove: boolean; locked: "builtin" | "scope" | null } {
  const allowed = p.editable !== false;
  return {
    edit: allowed && !p.builtin,
    toggle: allowed,
    remove: allowed && !p.builtin,
    locked: p.builtin ? "builtin" : allowed ? null : "scope",
  };
}

/**
 * A graph a device page can pick: the query parameters of /devices/{id}/graph.
 * series names the one line of a graph whose own series label means nothing
 * (a single-value poller's row "0", a row count).
 */
export type MetricItem = { id: string; label: string; params: Record<string, string>; unit?: string; series?: string };

/** metricItems lists the built-in graphs first, then each poller's graph fields and its row count. */
export function metricItems(builtin: string[], pollers: DevicePoller[], t: T): MetricItem[] {
  const out: MetricItem[] = builtin.map((k) => ({ id: k, label: t(`chart.${k}` as Key), params: { kind: k } }));
  for (const p of pollers) {
    for (const f of p.fields) {
      if (!f.graph) continue;
      const counter = f.type === "counter";
      out.push({
        id: `poller:${p.key}:${f.name}`,
        label: t("po.metric", { name: p.name, field: f.name }),
        params: { kind: counter ? "poller_counter" : "poller", poller: p.key, field: f.name },
        unit: counter ? `${f.unit}/s` : f.unit,
        ...(p.kind === "scalar" ? { series: f.name } : {}),
      });
    }
    if (p.count) {
      out.push({ id: `poller_rows:${p.key}`, label: t("po.rowCount", { name: p.name }), params: { kind: "poller_rows", poller: p.key }, series: t("po.rowsSeries") });
    }
  }
  return out;
}

/** prefillDraft starts a single-value poller from a walked OID; name is its MIB name ("IF-MIB::ifDescr.3"), if known. */
export function prefillDraft(oid: string, name: string): PollerDraft {
  const d = emptyDraft("scalar");
  const [head, ...suffix] = name.split(".");
  // An instance suffix longer than a table index means the name is only a
  // distant ancestor (the vendor MIB is not loaded): it says nothing about the value.
  const object = suffix.length <= 4 ? head : "";
  const field = (object.split("::").pop() ?? "").toLowerCase().replace(/[^a-z0-9_]/g, "_").replace(/^[^a-z]+/, "").slice(0, 32);
  d.fields[0] = { ...emptyField(), oid, name: field, mib: object };
  return d;
}

/** The comparisons a poller_value rule may use; enum fields compare their label with == or != only. */
export const RULE_OPS = [">", "<", ">=", "<=", "==", "!="];

/** ruleFields lists the fields a poller_value rule can watch: graphed numbers and enums. */
export function ruleFields(p: DevicePoller): DeviceField[] {
  return p.fields.filter((f) => f.graph || f.type === "enum");
}

export function ruleOps(f: DeviceField | undefined): string[] {
  return f?.type === "enum" ? ["==", "!="] : RULE_OPS;
}

/** ruleCondition shows a poller_value rule's test, e.g. "rx_dbm < -25" or "status != up". */
export function ruleCondition(p: RuleParams): string {
  return `${p.field ?? ""} ${p.op ?? ""} ${p.value ? p.value : p.threshold}`;
}

/** thresholdDefault is the threshold the rule form starts with when a kind is chosen. */
export function thresholdDefault(kind: string, current: number): number {
  return kind === "dhcp_pool_usage" ? 90 : current;
}

/** templateCondition adds how long a ready-made rule's test must hold, e.g. "status == down, selama 120 detik". */
export function templateCondition(tpl: RuleTemplate, t?: T): string {
  const s = ruleCondition(tpl.params);
  const n = tpl.params.for_seconds;
  if (!n) return s;
  return `${s}, ${t ? t("ru.holdFor", { n }) : `selama ${n} detik`}`;
}
