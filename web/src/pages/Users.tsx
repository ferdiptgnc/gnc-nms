import { useId, useState, type FormEvent } from "react";
import { api, type Role, type User } from "../api";
import { useAsync } from "../hooks";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { IconPlus } from "../components/icons";
import { ConfirmDelete, Empty, ErrorNote, Field, FormActions, Loading, Modal, PageHead, Select, TenantSelect, useToast } from "../components/ui";

const TENANT_ROLES: Role[] = ["tenant_admin", "tenant_viewer"];

export function Users() {
  const { t } = useI18n();
  const toast = useToast();
  const { me, tenantName, tenant } = useSession();
  const list = useAsync(() => api.get<User[]>("/users"), []);
  const [draft, setDraft] = useState<Partial<User> | null>(null);
  const [del, setDel] = useState<User | null>(null);
  const rows = (list.data ?? []).filter((u) => !tenant || u.tenant_id === tenant || u.assigned_tenants?.includes(tenant) || u.role === "platform_admin");
  const add = (
    <button
      type="button"
      className="btn btn-primary"
      onClick={() => setDraft({ role: me?.user.role === "platform_admin" ? "noc" : "tenant_viewer", tenant_id: me?.user.tenant_id ?? (tenant || null), assigned_tenants: [] })}
    >
      <IconPlus />
      {t("us.add")}
    </button>
  );
  return (
    <div>
      <PageHead title={t("us.title")}>{list.data && rows.length === 0 ? null : add}</PageHead>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : rows.length === 0 ? (
        <Empty action={add}>{t("us.empty")}</Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("common.name")}</th>
                <th>{t("us.email")}</th>
                <th>{t("us.role")}</th>
                <th>{t("common.tenant")}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {rows.map((u) => (
                <tr key={u.id}>
                  <td className="strong">{u.name || "—"}</td>
                  <td>{u.email}</td>
                  <td>{t(`role.${u.role}` as Key)}</td>
                  <td>
                    {u.tenant_id
                      ? tenantName(u.tenant_id)
                      : u.role === "noc"
                        ? (u.assigned_tenants ?? []).map(tenantName).join(", ") || "—"
                        : t("tenant.all")}
                  </td>
                  <td className="r nowrap">
                    <button type="button" className="btn btn-small btn-quiet" onClick={() => setDraft(u)}>
                      {t("common.edit")}
                    </button>
                    {u.id !== me?.user.id && (
                      <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(u)}>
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
      {draft && (
        <UserForm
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
          name={del.email}
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/users/${del.id}`);
            list.reload();
          }}
        />
      )}
    </div>
  );
}

function UserForm({ draft, onClose, onSaved }: { draft: Partial<User>; onClose: () => void; onSaved: () => void }) {
  const { t } = useI18n();
  const { me, tenants } = useSession();
  const platform = me?.user.role === "platform_admin";
  const roles: Role[] = platform ? ["platform_admin", "noc", "tenant_admin", "tenant_viewer"] : TENANT_ROLES;
  const self = draft.id === me?.user.id;
  const [v, setV] = useState({
    email: draft.email ?? "", name: draft.name ?? "", password: "", role: (draft.role ?? "tenant_viewer") as Role,
    tenant_id: draft.tenant_id ?? 0, assigned: draft.assigned_tenants ?? [],
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const tenantRole = TENANT_ROLES.includes(v.role);

  const pickTenant = tenantRole && platform;
  const reasonId = useId();
  const reason = pickTenant && !v.tenant_id ? t("add.reason.tenant") : null;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (reason) return;
    setBusy(true);
    setErr(null);
    const body: Record<string, unknown> = {
      name: v.name.trim(), role: v.role,
      tenant_id: tenantRole ? v.tenant_id || me?.user.tenant_id : null,
      assigned_tenants: v.role === "noc" ? v.assigned : [],
    };
    if (v.password) body.password = v.password;
    try {
      if (draft.id) await api.patch(`/users/${draft.id}`, body);
      else await api.post("/users", { ...body, email: v.email.trim() });
      onSaved();
    } catch (x) {
      setErr(x);
      setBusy(false);
    }
  };

  return (
    <Modal title={draft.id ? t("us.edit") : t("us.add")} onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <div className="form-grid">
          <Field label={t("us.email")} required>
            {(id) => <input id={id} type="email" required disabled={!!draft.id} autoComplete="off" value={v.email} onChange={(e) => setV({ ...v, email: e.target.value })} />}
          </Field>
          <Field label={t("common.name")}>
            {(id) => <input id={id} value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} />}
          </Field>
          <Field label={t("us.role")} help={self ? t("us.roleSelf") : undefined}>
            {(id) => (
              <Select id={id} value={v.role} disabled={self} options={roles.map((r) => ({ value: r, label: t(`role.${r}` as Key) }))} onChange={(role) => setV({ ...v, role })} />
            )}
          </Field>
          <Field label={t("us.password")} help={t("us.passwordHelp")} required={!draft.id}>
            {(id) => <input id={id} type="password" minLength={8} required={!draft.id} autoComplete="new-password" value={v.password} onChange={(e) => setV({ ...v, password: e.target.value })} />}
          </Field>
          {pickTenant && (
            <Field label={t("common.tenant")} required wide>
              {(id) => <TenantSelect id={id} value={v.tenant_id} tenants={tenants} onChange={(x) => setV({ ...v, tenant_id: x })} />}
            </Field>
          )}
          {v.role === "noc" && (
            <fieldset className="field-wide checks">
              <legend>{t("us.assigned")}</legend>
              {tenants.map((x) => (
                <label key={x.id} className="check">
                  <input
                    type="checkbox"
                    checked={v.assigned.includes(x.id)}
                    onChange={(e) => setV({ ...v, assigned: e.target.checked ? [...v.assigned, x.id] : v.assigned.filter((y) => y !== x.id) })}
                  />
                  {x.name}
                </label>
              ))}
            </fieldset>
          )}
        </div>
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
