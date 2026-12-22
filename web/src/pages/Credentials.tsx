import { useState, type FormEvent } from "react";
import { api, qs, type APICredential, type Credential } from "../api";
import { ROUTEROS_SETUP, credentialKind } from "../components/credentialData";
import { useAsync } from "../hooks";
import { canEditTenant, useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtTime } from "../format";
import { ConfirmDelete, Empty, ErrorNote, Field, Loading, Modal, PageHead, TenantSelect, useToast } from "../components/ui";

type Row = Credential | APICredential;

// The two kinds have their own tables, so their ids can collide.
const endpoint = (c: Row) => ("kind" in c ? "/api-credentials" : "/credentials");

export function Credentials() {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { me, scope, isStaff, tenant, tenantName } = useSession();
  const list = useAsync(async () => {
    const [snmp, routeros] = await Promise.all([
      api.get<Credential[]>(`/credentials${qs(scope)}`),
      api.get<APICredential[]>(`/api-credentials${qs(scope)}`),
    ]);
    return [...snmp, ...routeros].sort((a, b) => a.tenant_id - b.tenant_id || a.name.localeCompare(b.name));
  }, [scope]);
  const [adding, setAdding] = useState(false);
  const [del, setDel] = useState<Row | null>(null);
  const showTenant = isStaff && !tenant;
  const add = me?.can_edit && (
    <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
      {t("cr.add")}
    </button>
  );

  return (
    <div>
      <PageHead title={t("cr.title")} sub={t("cr.note")}>
        {list.data?.length ? add : null}
      </PageHead>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <Empty action={add}>{t("cr.empty")}</Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("common.name")}</th>
                <th>{t("cr.kind")}</th>
                {showTenant && <th>{t("common.tenant")}</th>}
                <th>{t("te.created")}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.data.map((c) => (
                <tr key={`${endpoint(c)}/${c.id}`}>
                  <td className="strong">{c.name}</td>
                  <td>{credentialKind(c, t)}</td>
                  {showTenant && <td>{tenantName(c.tenant_id)}</td>}
                  <td>{fmtTime(c.created_at, locale)}</td>
                  <td className="r">
                    {canEditTenant(me, c.tenant_id) && (
                      <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(c)}>
                        {t("common.delete")}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {adding && (
        <CredentialForm
          onClose={() => setAdding(false)}
          onSaved={() => {
            setAdding(false);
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
            await api.del(`${endpoint(del)}/${del.id}`);
            list.reload();
          }}
        />
      )}
    </div>
  );
}

function CredentialForm({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const { t } = useI18n();
  const { isStaff, tenants, tenant } = useSession();
  const [v, setV] = useState({ tenant_id: tenant, name: "", version: "2c", community: "", user: "", auth_proto: "SHA", auth_pass: "", priv_proto: "AES", priv_pass: "" });
  const [kind, setKind] = useState<"snmp" | "routeros">("snmp");
  // port null follows the mode until the user types one.
  const [ros, setRos] = useState<{ user: string; password: string; tls_mode: APICredential["tls_mode"]; port: string | null }>({ user: "", password: "", tls_mode: "tls_pinned", port: null });
  const port = ros.port ?? (ros.tls_mode === "plain" ? "8728" : "8729");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const set = (k: keyof typeof v, x: string | number) => setV((o) => ({ ...o, [k]: x }));
  const v3 = v.version === "3";

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    const body = v3
      ? { tenant_id: v.tenant_id, name: v.name.trim(), version: "3", user: v.user, auth_proto: v.auth_pass ? v.auth_proto : "", auth_pass: v.auth_pass, priv_proto: v.priv_pass ? v.priv_proto : "", priv_pass: v.priv_pass }
      : { tenant_id: v.tenant_id, name: v.name.trim(), version: v.version, community: v.community };
    try {
      if (kind === "routeros")
        await api.post("/api-credentials", { tenant_id: v.tenant_id, name: v.name.trim(), user: ros.user.trim(), password: ros.password, port: Number(port), tls_mode: ros.tls_mode });
      else await api.post("/credentials", body);
      onSaved();
    } catch (x) {
      setErr(x);
      setBusy(false);
    }
  };

  return (
    <Modal title={t("cr.add")} onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <div className="form-grid">
          <Field label={t("cr.kind")} wide>
            {(id) => (
              <select id={id} value={kind} onChange={(e) => setKind(e.target.value as typeof kind)}>
                <option value="snmp">{t("cr.kindSnmp")}</option>
                <option value="routeros">{t("cr.kindRouterOS")}</option>
              </select>
            )}
          </Field>
          {isStaff && (
            <Field label={t("common.tenant")} wide>
              {(id) => <TenantSelect id={id} value={v.tenant_id} tenants={tenants} onChange={(x) => set("tenant_id", x)} />}
            </Field>
          )}
          <Field label={t("common.name")}>
            {(id) => <input id={id} required value={v.name} onChange={(e) => set("name", e.target.value)} placeholder={kind === "snmp" ? "Core v2c" : "Router kantor"} />}
          </Field>
          {kind === "snmp" ? (
            <>
              <Field label={t("cr.version")}>
                {(id) => (
                  <select id={id} value={v.version} onChange={(e) => set("version", e.target.value)}>
                    <option value="1">v1</option>
                    <option value="2c">v2c</option>
                    <option value="3">v3</option>
                  </select>
                )}
              </Field>
              {!v3 ? (
                <Field label={t("cr.community")} wide>
                  {(id) => <input id={id} type="password" autoComplete="new-password" required value={v.community} onChange={(e) => set("community", e.target.value)} />}
                </Field>
              ) : (
                <>
                  <Field label={t("cr.user")} wide>
                    {(id) => <input id={id} required autoComplete="off" value={v.user} onChange={(e) => set("user", e.target.value)} />}
                  </Field>
                  <Field label={t("cr.authProto")}>
                    {(id) => (
                      <select id={id} value={v.auth_proto} onChange={(e) => set("auth_proto", e.target.value)}>
                        {["MD5", "SHA", "SHA256", "SHA512"].map((p) => (
                          <option key={p}>{p}</option>
                        ))}
                      </select>
                    )}
                  </Field>
                  <Field label={t("cr.authPass")}>
                    {(id) => <input id={id} type="password" autoComplete="new-password" value={v.auth_pass} onChange={(e) => set("auth_pass", e.target.value)} />}
                  </Field>
                  <Field label={t("cr.privProto")}>
                    {(id) => (
                      <select id={id} value={v.priv_proto} onChange={(e) => set("priv_proto", e.target.value)}>
                        {["DES", "AES", "AES256"].map((p) => (
                          <option key={p}>{p}</option>
                        ))}
                      </select>
                    )}
                  </Field>
                  <Field label={t("cr.privPass")}>
                    {(id) => <input id={id} type="password" autoComplete="new-password" value={v.priv_pass} onChange={(e) => set("priv_pass", e.target.value)} />}
                  </Field>
                </>
              )}
            </>
          ) : (
            <>
              <Field label={t("cr.rosUser")}>
                {(id) => <input id={id} required autoComplete="off" value={ros.user} onChange={(e) => setRos({ ...ros, user: e.target.value })} />}
              </Field>
              <Field label={t("cr.rosPass")} wide>
                {(id) => <input id={id} type="password" autoComplete="new-password" required value={ros.password} onChange={(e) => setRos({ ...ros, password: e.target.value })} />}
              </Field>
              <Field label={t("cr.mode")} help={ros.tls_mode === "plain" ? t("cr.plainWarn") : undefined}>
                {(id) => (
                  <select id={id} value={ros.tls_mode} onChange={(e) => setRos({ ...ros, tls_mode: e.target.value as APICredential["tls_mode"] })}>
                    <option value="tls_pinned">{t("cr.modeTls")}</option>
                    <option value="plain">{t("cr.modePlain")}</option>
                  </select>
                )}
              </Field>
              <Field label={t("cr.port")}>
                {(id) => <input id={id} type="number" min={1} max={65535} required value={port} onChange={(e) => setRos({ ...ros, port: e.target.value })} />}
              </Field>
              <details className="field-wide">
                <summary>{t("cr.setup")}</summary>
                <pre className="mono" style={{ overflowX: "auto" }}>{ROUTEROS_SETUP}</pre>
                <small className="muted">{t("cr.setupNote")}</small>
              </details>
            </>
          )}
        </div>
        <ErrorNote error={err} />
        <div className="form-actions">
          <button type="button" className="btn btn-quiet" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || !v.tenant_id}>
            {t("common.save")}
          </button>
        </div>
      </form>
    </Modal>
  );
}
