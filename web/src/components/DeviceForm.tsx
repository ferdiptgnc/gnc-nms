import { useEffect, useId, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { api, qs, type APICredential, type Credential, type Device } from "../api";
import { useAsync } from "../hooks";
import { useI18n } from "../i18n";
import { useSession } from "../session";
import { ErrorNote, Field, Select, Tooltip, errText, useToast } from "./ui";
import { IconAlertTriangle, IconBuilding, IconKey, IconPlus, IconX } from "./icons";
import { pinState, pinText } from "./credentialData";
import { parentOptions, parseTags, saveBlockReason, type DeviceFormValue } from "./deviceFormData";

/** What a save sends: without parent_id when the parent is hidden, so that it stays. */
export type DevicePayload = Omit<DeviceFormValue, "parent_id"> & { parent_id?: number | null };

export function fromDevice(d: Device): DeviceFormValue {
  return {
    tenant_id: d.tenant_id, ip: d.ip, hostname: d.hostname, snmp_credential_id: d.snmp_credential_id, snmp_port: d.snmp_port || 161,
    parent_id: d.parent_id, location: d.location, tags: d.tags ?? [], disabled: d.disabled,
    api_credential_id: d.api_credential_id,
  };
}

export function emptyDevice(tenant: number): DeviceFormValue {
  return { tenant_id: tenant, ip: "", hostname: "", snmp_credential_id: null, snmp_port: 161, parent_id: null, location: "", tags: [], disabled: false, api_credential_id: null };
}

/** A row of a form: what the fields are for on the left, the fields on the right. */
export function FormSection({ title, help, children }: { title: string; help: string; children: ReactNode }) {
  const id = useId();
  return (
    <div className="dsec" role="group" aria-labelledby={id}>
      <div className="dsec-intro">
        <h2 id={id}>{title}</h2>
        <p>{help}</p>
      </div>
      <div className="form-grid">{children}</div>
    </div>
  );
}

/** The foot of a form: why it cannot be sent yet, next to the buttons. */
export function FormFoot({ reason, reasonId, children }: { reason: string | null; reasonId: string; children: ReactNode }) {
  return (
    <div className="dfoot">
      {reason && (
        <p id={reasonId} className="dfoot-reason">
          <IconAlertTriangle />
          {reason}
        </p>
      )}
      <div className="dfoot-actions">{children}</div>
    </div>
  );
}

/** Tags as chips; Enter or a comma ends one, Backspace on an empty input takes the last one back. */
function TagInput({ id, tags, text, onText, onTags }: { id: string; tags: string[]; text: string; onText: (s: string) => void; onTags: (t: string[]) => void }) {
  const { t } = useI18n();
  const commit = () => {
    onTags(parseTags(tags, text));
    onText("");
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if ((e.key === "Enter" && text.trim()) || e.key === ",") {
      e.preventDefault();
      commit();
    } else if (e.key === "Backspace" && !text) {
      onTags(tags.slice(0, -1));
    }
  };
  return (
    <div className="tags">
      {tags.map((tag) => (
        <span key={tag} className="tag">
          {tag}
          <Tooltip label={t("add.removeTag", { tag })}>
            <button type="button" aria-label={t("add.removeTag", { tag })} onClick={() => onTags(tags.filter((x) => x !== tag))}>
              <IconX size={12} />
            </button>
          </Tooltip>
        </span>
      ))}
      <input id={id} value={text} onChange={(e) => onText(e.target.value)} onKeyDown={onKey} onBlur={commit} autoComplete="off" />
    </div>
  );
}

/**
 * DeviceForm edits the user-settable fields of a device; editing keeps the
 * tenant fixed. `aside` draws a column beside the form from what is typed.
 */
export function DeviceForm({
  initial,
  editing,
  parentHidden,
  pin,
  onPinReset,
  submitLabel,
  onSubmit,
  onCancel,
  aside,
}: {
  initial: DeviceFormValue;
  editing?: number;
  /** The parent belongs to a customer the user may not see, and stays as it is. */
  parentHidden?: boolean;
  pin?: string;
  onPinReset?: () => void;
  submitLabel: string;
  onSubmit: (v: DevicePayload) => Promise<void>;
  onCancel?: () => void;
  aside?: (v: DeviceFormValue) => ReactNode;
}) {
  const { t } = useI18n();
  const { me, isStaff, tenants } = useSession();
  const toast = useToast();
  const reasonId = useId();
  const [resetting, setResetting] = useState(false);
  const [v, setV] = useState(initial);
  const [tagText, setTagText] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const anyTenant = me?.user.role === "platform_admin";
  const creds = useAsync(() => (v.tenant_id ? api.get<Credential[]>(`/credentials${qs({ tenant: v.tenant_id })}`) : Promise.resolve([])), [v.tenant_id]);
  const apiCreds = useAsync(() => (v.tenant_id ? api.get<APICredential[]>(`/api-credentials${qs({ tenant: v.tenant_id })}`) : Promise.resolve([])), [v.tenant_id]);
  const listed = anyTenant ? 0 : v.tenant_id;
  const devices = useAsync(() => (anyTenant || v.tenant_id ? api.get<Device[]>(`/devices${qs({ tenant: listed })}`) : Promise.resolve([])), [listed]);
  const parents = parentOptions(devices.data ?? [], me, v.tenant_id, editing);
  const set = <K extends keyof DeviceFormValue>(k: K, x: DeviceFormValue[K]) => setV((o) => ({ ...o, [k]: x }));
  const pinLine = pinState(apiCreds.data, v.api_credential_id, pin ?? "");
  const reason = saveBlockReason(v, t);
  // What a list shows for a value it does not hold: still coming, or failed.
  const waiting = (list: { loading: boolean; error: unknown }) => (list.loading ? t("common.loading") : list.error ? t("add.listFailed") : undefined);

  // A parent from the URL that cannot be picked must not be saved unseen.
  useEffect(() => {
    if (editing !== undefined || !devices.data || devices.loading || !v.tenant_id || v.parent_id === null) return;
    if (!parents.some((p) => p.value === v.parent_id)) set("parent_id", null);
  }, [devices.data, devices.loading]);

  const resetPin = async () => {
    setResetting(true);
    try {
      await api.post<Device>(`/devices/${editing}/api-pin/reset`);
      toast(t("add.pinResetDone"));
      onPinReset?.();
    } catch (x) {
      toast(errText(x, t), "err");
    } finally {
      setResetting(false);
    }
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (reason) return;
    setBusy(true);
    setErr(null);
    const { parent_id, ...rest } = v;
    try {
      await onSubmit({ ...rest, ip: v.ip.trim(), hostname: v.hostname.trim(), tags: parseTags(v.tags, tagText), ...(parentHidden ? {} : { parent_id }) });
    } catch (x) {
      setErr(x);
    } finally {
      setBusy(false);
    }
  };

  const key = <IconKey />;
  const form = (
    <form className="pnl dform" onSubmit={submit}>
      <FormSection title={t("add.identity")} help={t("add.identityHelp")}>
        {isStaff && editing === undefined && (
          <Field label={t("common.tenant")} required wide>
            {(id) => (
              <Select
                id={id}
                value={v.tenant_id}
                placeholder={t("common.pickTenant")}
                searchable={tenants.length > 8}
                options={tenants.map((x) => ({ value: x.id, label: x.name, icon: <IconBuilding /> }))}
                onChange={(x) => setV((o) => ({ ...o, tenant_id: x, snmp_credential_id: null, api_credential_id: null, parent_id: anyTenant ? o.parent_id : null }))}
              />
            )}
          </Field>
        )}
        <Field label={t("add.ip")} required>
          {(id) => <input id={id} className="mono" required inputMode="decimal" autoComplete="off" value={v.ip} onChange={(e) => set("ip", e.target.value)} placeholder="10.10.0.1" />}
        </Field>
        <Field label={t("add.hostname")}>
          {(id) => <input id={id} value={v.hostname} onChange={(e) => set("hostname", e.target.value)} placeholder={t("add.hostnamePlaceholder")} />}
        </Field>
      </FormSection>

      <FormSection title={t("add.access")} help={t("add.accessHelp")}>
        <Field label={t("add.credential")}>
          {(id) => (
            <>
              <Select
                id={id}
                value={v.snmp_credential_id}
                placeholder={waiting(creds)}
                // After a failed load, what is left is another customer's list.
                options={[{ value: null, label: t("add.pingOnly"), icon: key }, ...(creds.error ? [] : (creds.data ?? [])).map((c) => ({ value: c.id as number | null, label: `${c.name} (v${c.version})`, icon: key }))]}
                onChange={(x) => set("snmp_credential_id", x)}
              />
              <ErrorNote error={creds.error} onRetry={creds.reload} />
            </>
          )}
        </Field>
        <Field label={t("add.port")}>
          {(id) => <input id={id} type="number" min={1} max={65535} value={v.snmp_port} onChange={(e) => set("snmp_port", Number(e.target.value) || 161)} />}
        </Field>
        <Field label={t("add.apiCredential")} help={t("add.apiCredentialHelp")} wide>
          {(id) => (
            <>
              <Select
                id={id}
                value={v.api_credential_id}
                placeholder={waiting(apiCreds)}
                options={[{ value: null, label: t("add.noApi") }, ...(apiCreds.error ? [] : (apiCreds.data ?? [])).map((c) => ({ value: c.id as number | null, label: c.name }))]}
                onChange={(x) => set("api_credential_id", x)}
              />
              <ErrorNote error={apiCreds.error} onRetry={apiCreds.reload} />
            </>
          )}
        </Field>
        {editing !== undefined && initial.api_credential_id !== null && (
          <div className="field-wide pin-status">
            {pinLine === "pinned" ? (
              <>
                <span>
                  {t("add.pinned")} <span className="mono">{pinText(pin ?? "")}</span>
                </span>
                <button type="button" className="btn btn-small" onClick={resetPin} disabled={resetting}>
                  {t("add.pinReset")}
                </button>
              </>
            ) : (
              <span className="muted small">{t(pinLine === "plain" ? "add.pinPlain" : "add.notPinned")}</span>
            )}
          </div>
        )}
      </FormSection>

      <FormSection title={t("add.placement")} help={t("add.placementHelp")}>
        <Field label={t("add.parent")} help={t(parentHidden ? "add.parentOutside" : "add.parentHelp")} wide>
          {(id) =>
            parentHidden ? (
              <Select id={id} value={null} disabled options={[]} placeholder={t("map.external")} onChange={() => {}} />
            ) : (
              <>
                <Select
                  id={id}
                  value={v.parent_id}
                  searchable={parents.length > 8}
                  placeholder={waiting(devices)}
                  options={[{ value: null, label: t("add.noParent") }, ...(devices.error ? [] : parents)]}
                  onChange={(x) => set("parent_id", x)}
                />
                <ErrorNote error={devices.error} onRetry={devices.reload} />
              </>
            )
          }
        </Field>
        <Field label={t("add.location")}>
          {(id) => <input id={id} value={v.location} onChange={(e) => set("location", e.target.value)} placeholder={t("add.locationPlaceholder")} />}
        </Field>
        <Field label={t("add.tags")} help={t("add.tagsHelp")}>
          {(id) => <TagInput id={id} tags={v.tags} text={tagText} onText={setTagText} onTags={(x) => set("tags", x)} />}
        </Field>
        {editing !== undefined && (
          <label className="check field-wide">
            <input type="checkbox" checked={!v.disabled} onChange={(e) => set("disabled", !e.target.checked)} />
            {t("common.enabled")}
          </label>
        )}
      </FormSection>

      {!!err && (
        <div className="dform-error">
          <ErrorNote error={err} />
        </div>
      )}
      <FormFoot reason={reason} reasonId={reasonId}>
        {onCancel && (
          <button type="button" className="btn" onClick={onCancel}>
            {t("common.cancel")}
          </button>
        )}
        <button className="btn btn-primary" disabled={busy || !!reason} aria-describedby={reason ? reasonId : undefined}>
          {editing === undefined && <IconPlus />}
          {submitLabel}
        </button>
      </FormFoot>
    </form>
  );
  if (!aside) return form;
  return (
    <div className="add-cols">
      {form}
      {aside(v)}
    </div>
  );
}
