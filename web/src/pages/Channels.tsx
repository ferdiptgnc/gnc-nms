import { useId, useState, type FormEvent } from "react";
import { api, qs, type Channel, type ChannelKind } from "../api";
import { useAsync } from "../hooks";
import { canEditTenant, useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { IconPlus, IconSend } from "../components/icons";
import { ConfirmDelete, Empty, ErrorNote, Field, FormActions, Loading, Modal, PageHead, Select, TenantSelect, errText, useToast } from "../components/ui";

const KINDS: ChannelKind[] = ["telegram", "whatsapp_cloud", "whatsapp_gateway", "email", "webhook"];

type FieldSpec = { key: string; label: Key; type?: "password" | "number" | "textarea" | "url"; required?: boolean; placeholder?: string };
const FIELDS: Record<ChannelKind, FieldSpec[]> = {
  telegram: [
    { key: "bot_token", label: "chf.bot_token", type: "password", required: true },
    { key: "chat_id", label: "chf.chat_id", required: true, placeholder: "-1001234567890" },
  ],
  whatsapp_cloud: [
    { key: "token", label: "chf.token", type: "password", required: true },
    { key: "phone_number_id", label: "chf.phone_number_id", required: true },
    { key: "to", label: "chf.to", required: true, placeholder: "6281234567890" },
    { key: "template", label: "chf.template" },
  ],
  whatsapp_gateway: [
    { key: "url", label: "chf.url", type: "url", required: true, placeholder: "https://gateway.example/send" },
    { key: "method", label: "chf.method", placeholder: "POST" },
    { key: "headers", label: "chf.headers", type: "textarea", placeholder: "Authorization: Bearer …" },
    { key: "body_template", label: "chf.body_template", type: "textarea", required: true, placeholder: '{"phone":"{{.Phone}}","message":"{{.Text}}"}' },
    { key: "phone", label: "chf.phone", required: true, placeholder: "6281234567890" },
  ],
  email: [
    { key: "host", label: "chf.host", required: true, placeholder: "smtp.example.com" },
    { key: "port", label: "chf.port", type: "number", placeholder: "587" },
    { key: "user", label: "chf.user" },
    { key: "pass", label: "chf.pass", type: "password" },
    { key: "from", label: "chf.from", required: true, placeholder: "noc@gnc.example" },
    { key: "to", label: "chf.toEmail", required: true },
  ],
  webhook: [
    { key: "url", label: "chf.url", type: "url", required: true },
    { key: "secret", label: "chf.secret", type: "password" },
  ],
};

/** buildConfig turns form strings into the JSON each notifier expects. */
export function buildConfig(kind: ChannelKind, vals: Record<string, string>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const f of FIELDS[kind]) {
    const v = (vals[f.key] ?? "").trim();
    if (!v) continue;
    if (f.key === "headers") {
      const h: Record<string, string> = {};
      for (const line of v.split("\n")) {
        const i = line.indexOf(":");
        if (i > 0) h[line.slice(0, i).trim()] = line.slice(i + 1).trim();
      }
      out.headers = h;
    } else if (f.type === "number") out[f.key] = Number(v);
    else out[f.key] = v;
  }
  return out;
}

type Draft = { id?: number; tenant_id: number; kind: ChannelKind; name: string; enabled: boolean };

export function Channels() {
  const { t } = useI18n();
  const toast = useToast();
  const { me, scope, isStaff, tenant, tenantName } = useSession();
  const list = useAsync(() => api.get<Channel[]>(`/channels${qs(scope)}`), [scope]);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [del, setDel] = useState<Channel | null>(null);
  const [testing, setTesting] = useState(0);
  const showTenant = isStaff && !tenant;

  const test = async (c: Channel) => {
    setTesting(c.id);
    try {
      await api.post(`/channels/${c.id}/test`);
      toast(t("ch.testOk"));
    } catch (e) {
      toast(errText(e, t), "err");
    } finally {
      setTesting(0);
    }
  };

  const add = me?.can_edit && (
    <button type="button" className="btn btn-primary" onClick={() => setDraft({ tenant_id: tenant, kind: "telegram", name: "", enabled: true })}>
      <IconPlus />
      {t("ch.add")}
    </button>
  );

  return (
    <div>
      <PageHead title={t("ch.title")}>{list.data?.length ? add : null}</PageHead>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <Empty action={add}>{t("ch.empty")}</Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("common.name")}</th>
                {showTenant && <th>{t("common.tenant")}</th>}
                <th>{t("ch.kind")}</th>
                <th>{t("col.state")}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.data.map((c) => {
                const editable = canEditTenant(me, c.tenant_id);
                return (
                  <tr key={c.id} className={c.enabled ? undefined : "row-off"}>
                    <td className="strong">{c.name}</td>
                    {showTenant && <td>{tenantName(c.tenant_id)}</td>}
                    <td>{t(`chk.${c.kind}` as Key)}</td>
                    <td>{c.enabled ? t("common.enabled") : t("common.disabled")}</td>
                    <td className="r nowrap">
                      {editable && (
                        <>
                          <button type="button" className="btn btn-small" disabled={testing === c.id} onClick={() => void test(c)}>
                            <IconSend />
                            {t("ch.test")}
                          </button>
                          <button type="button" className="btn btn-small btn-quiet" onClick={() => setDraft({ id: c.id, tenant_id: c.tenant_id, kind: c.kind, name: c.name, enabled: c.enabled })}>
                            {t("common.edit")}
                          </button>
                          <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(c)}>
                            {t("common.delete")}
                          </button>
                        </>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {draft && (
        <ChannelForm
          draft={draft}
          onClose={() => setDraft(null)}
          onSaved={() => {
            setDraft(null);
            list.reload();
            toast(t("common.saved"));
          }}
        />
      )}
      {del && (
        <ConfirmDelete
          name={del.name}
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/channels/${del.id}`);
            list.reload();
          }}
        />
      )}
    </div>
  );
}

function ChannelForm({ draft, onClose, onSaved }: { draft: Draft; onClose: () => void; onSaved: () => void }) {
  const { t } = useI18n();
  const { isStaff, tenants } = useSession();
  const [v, setV] = useState(draft);
  const [vals, setVals] = useState<Record<string, string>>({});
  const [replace, setReplace] = useState(!draft.id);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);

  const reasonId = useId();
  const reason = v.tenant_id ? null : t("add.reason.tenant");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (reason) return;
    setBusy(true);
    setErr(null);
    const body: Record<string, unknown> = { tenant_id: v.tenant_id, kind: v.kind, name: v.name.trim(), enabled: v.enabled };
    if (replace) body.config = buildConfig(v.kind, vals);
    try {
      if (v.id) await api.patch(`/channels/${v.id}`, body);
      else await api.post("/channels", body);
      onSaved();
    } catch (x) {
      setErr(x);
      setBusy(false);
    }
  };

  return (
    <Modal title={v.id ? t("ch.edit") : t("ch.add")} onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <div className="form-grid">
          {isStaff && !v.id && (
            <Field label={t("common.tenant")} required wide>
              {(id) => <TenantSelect id={id} value={v.tenant_id} tenants={tenants} onChange={(x) => setV({ ...v, tenant_id: x })} />}
            </Field>
          )}
          <Field label={t("common.name")} required>
            {(id) => <input id={id} required value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} placeholder="NOC Telegram" />}
          </Field>
          <Field label={t("ch.kind")} help={v.id ? t("ch.kindFixed") : undefined}>
            {(id) => (
              <Select
                id={id}
                value={v.kind}
                disabled={!!v.id}
                options={KINDS.map((k) => ({ value: k, label: t(`chk.${k}` as Key) }))}
                onChange={(kind) => setV({ ...v, kind })}
              />
            )}
          </Field>
          {v.id && (
            <label className="check field-wide">
              <input type="checkbox" checked={!replace} onChange={(e) => setReplace(!e.target.checked)} />
              {t("ch.keepConfig")}
            </label>
          )}
          {replace &&
            FIELDS[v.kind].map((f) => (
              <Field key={f.key} label={t(f.label)} wide={f.type === "textarea"} required={f.required}>
                {(id) =>
                  f.type === "textarea" ? (
                    <textarea id={id} rows={3} required={f.required} placeholder={f.placeholder} value={vals[f.key] ?? ""} onChange={(e) => setVals({ ...vals, [f.key]: e.target.value })} />
                  ) : (
                    <input
                      id={id}
                      type={f.type ?? "text"}
                      required={f.required}
                      placeholder={f.placeholder}
                      autoComplete={f.type === "password" ? "new-password" : "off"}
                      value={vals[f.key] ?? ""}
                      onChange={(e) => setVals({ ...vals, [f.key]: e.target.value })}
                    />
                  )
                }
              </Field>
            ))}
          <label className="check field-wide">
            <input type="checkbox" checked={v.enabled} onChange={(e) => setV({ ...v, enabled: e.target.checked })} />
            {t("common.enabled")}
          </label>
        </div>
        <p className="muted small">{t("ch.secretNote")}</p>
        <ErrorNote error={err} />
        <FormActions reason={reason} reasonId={reasonId}>
          <button type="button" className="btn btn-quiet" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || !!reason} aria-describedby={reason ? reasonId : undefined}>
            {t("common.save")}
          </button>
        </FormActions>
      </form>
    </Modal>
  );
}
