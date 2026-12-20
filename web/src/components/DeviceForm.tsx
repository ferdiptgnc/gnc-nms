import { useMemo, useState, type FormEvent } from "react";
import { api, qs, type Credential, type Device } from "../api";
import { useAsync } from "../hooks";
import { useI18n } from "../i18n";
import { useSession } from "../session";
import { ErrorNote, Field, TenantSelect } from "./ui";

export type DeviceInput = {
  tenant_id: number; ip: string; hostname: string; snmp_credential_id: number | null; snmp_port: number;
  parent_id: number | null; location: string; tags: string[]; disabled: boolean;
};

export function fromDevice(d: Device): DeviceInput {
  return {
    tenant_id: d.tenant_id, ip: d.ip, hostname: d.hostname, snmp_credential_id: d.snmp_credential_id, snmp_port: d.snmp_port || 161,
    parent_id: d.parent_id, location: d.location, tags: d.tags ?? [], disabled: d.disabled,
  };
}

/** DeviceForm edits the user-settable fields of a device; editing keeps the tenant fixed. */
export function DeviceForm({ initial, editing, submitLabel, onSubmit, onCancel }: { initial: DeviceInput; editing?: number; submitLabel: string; onSubmit: (v: DeviceInput) => Promise<void>; onCancel?: () => void }) {
  const { t } = useI18n();
  const { isStaff, tenants } = useSession();
  const [v, setV] = useState(initial);
  const [tags, setTags] = useState(initial.tags.join(", "));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const creds = useAsync(() => (v.tenant_id ? api.get<Credential[]>(`/credentials${qs({ tenant: v.tenant_id })}`) : Promise.resolve([])), [v.tenant_id]);
  const devices = useAsync(() => (v.tenant_id ? api.get<Device[]>(`/devices${qs({ tenant: v.tenant_id })}`) : Promise.resolve([])), [v.tenant_id]);
  const parents = useMemo(() => (devices.data ?? []).filter((d) => d.id !== editing), [devices.data, editing]);
  const set = <K extends keyof DeviceInput>(k: K, x: DeviceInput[K]) => setV((o) => ({ ...o, [k]: x }));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      await onSubmit({ ...v, ip: v.ip.trim(), hostname: v.hostname.trim(), tags: tags.split(",").map((s) => s.trim()).filter(Boolean) });
    } catch (x) {
      setErr(x);
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className="form" onSubmit={submit}>
      <div className="form-grid">
        {isStaff && !editing && (
          <Field label={t("common.tenant")} wide>
            {(id) => (
              <TenantSelect
                id={id}
                value={v.tenant_id}
                tenants={tenants}
                onChange={(x) => setV((o) => ({ ...o, tenant_id: x, snmp_credential_id: null, parent_id: null }))}
              />
            )}
          </Field>
        )}
        <Field label={t("add.ip")}>
          {(id) => <input id={id} className="mono" required inputMode="decimal" autoComplete="off" value={v.ip} onChange={(e) => set("ip", e.target.value)} placeholder="10.10.0.1" />}
        </Field>
        <Field label={t("add.hostname")} help={t("add.hostnameHelp")}>
          {(id) => <input id={id} value={v.hostname} onChange={(e) => set("hostname", e.target.value)} />}
        </Field>
        <Field label={t("add.credential")}>
          {(id) => (
            <select id={id} value={v.snmp_credential_id ?? ""} onChange={(e) => set("snmp_credential_id", e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t("add.pingOnly")}</option>
              {(creds.data ?? []).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name} (v{c.version})
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t("add.port")}>
          {(id) => <input id={id} type="number" min={1} max={65535} value={v.snmp_port} onChange={(e) => set("snmp_port", Number(e.target.value) || 161)} />}
        </Field>
        <Field label={t("add.parent")} help={t("add.parentHelp")} wide>
          {(id) => (
            <select id={id} value={v.parent_id ?? ""} onChange={(e) => set("parent_id", e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t("add.noParent")}</option>
              {parents.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.hostname} ({d.ip})
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t("add.location")}>
          {(id) => <input id={id} value={v.location} onChange={(e) => set("location", e.target.value)} />}
        </Field>
        <Field label={t("add.tags")} help={t("add.tagsHelp")}>
          {(id) => <input id={id} value={tags} onChange={(e) => setTags(e.target.value)} />}
        </Field>
        {editing !== undefined && (
          <label className="check field-wide">
            <input type="checkbox" checked={!v.disabled} onChange={(e) => set("disabled", !e.target.checked)} />
            {t("common.enabled")}
          </label>
        )}
      </div>
      <ErrorNote error={err} />
      <div className="form-actions">
        {onCancel && (
          <button type="button" className="btn btn-quiet" onClick={onCancel}>
            {t("common.cancel")}
          </button>
        )}
        <button className="btn btn-primary" disabled={busy || !v.tenant_id}>
          {submitLabel}
        </button>
      </div>
    </form>
  );
}

export function emptyDevice(tenant: number): DeviceInput {
  return { tenant_id: tenant, ip: "", hostname: "", snmp_credential_id: null, snmp_port: 161, parent_id: null, location: "", tags: [], disabled: false };
}
