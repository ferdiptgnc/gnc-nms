import { useState, type FormEvent } from "react";
import { api, type Tenant } from "../api";
import { useAsync } from "../hooks";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtTime } from "../format";
import { IconPlus } from "../components/icons";
import { fmtTarget } from "./reportData";
import { ConfirmDelete, Empty, ErrorNote, Field, FormActions, Loading, Modal, PageHead, useToast } from "../components/ui";

export function Tenants() {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { me, refresh } = useSession();
  const list = useAsync(() => api.get<Tenant[]>("/tenants"), []);
  const [draft, setDraft] = useState<Partial<Tenant> | null>(null);
  const [del, setDel] = useState<Tenant | null>(null);
  const admin = me?.user.role === "platform_admin";
  // NOC staff may change the SLA target and nothing else.
  const noc = me?.user.role === "noc";
  const saved = () => {
    setDraft(null);
    list.reload();
    void refresh();
    toast(t("common.saved"));
  };
  const add = admin && (
    <button type="button" className="btn btn-primary" onClick={() => setDraft({ name: "", slug: "", down_after: 3, sla_target: 99.5 })}>
      <IconPlus />
      {t("te.add")}
    </button>
  );

  return (
    <div>
      <PageHead title={t("te.title")}>{list.data?.length ? add : null}</PageHead>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <Empty action={add}>{t("te.empty")}</Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("common.name")}</th>
                <th>{t("te.slug")}</th>
                <th className="r">{t("te.downAfter")}</th>
                <th className="r">{t("te.target")}</th>
                <th>{t("te.created")}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.data.map((x) => (
                <tr key={x.id}>
                  <td className="strong">{x.name}</td>
                  <td className="num">{x.slug}</td>
                  <td className="r num">{x.down_after}</td>
                  <td className="r num">{fmtTarget(x.sla_target)}</td>
                  <td>{fmtTime(x.created_at, locale)}</td>
                  <td className="r nowrap">
                    {(admin || noc) && (
                      <button type="button" className="btn btn-small btn-quiet" onClick={() => setDraft(x)}>
                        {t("common.edit")}
                      </button>
                    )}
                    {admin && (
                        <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(x)}>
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
      {draft && <TenantForm draft={draft} targetOnly={noc} onClose={() => setDraft(null)} onSaved={saved} />}
      {del && (
        <ConfirmDelete
          name={del.name}
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/tenants/${del.id}`);
            list.reload();
            void refresh();
          }}
        />
      )}
    </div>
  );
}

function TenantForm({ draft, targetOnly, onClose, onSaved }: { draft: Partial<Tenant>; targetOnly: boolean; onClose: () => void; onSaved: () => void }) {
  const { t } = useI18n();
  const [v, setV] = useState({ name: draft.name ?? "", slug: draft.slug ?? "", down_after: draft.down_after ?? 3 });
  // The target stays as typed, so that a half-typed "99." is not rewritten.
  const [target, setTarget] = useState(String(draft.sla_target ?? 99.5));
  // A finer target set through the API must not block saving the other fields.
  const step = Number.isInteger(Math.round((draft.sla_target ?? 99.5) * 1000) / 100) ? 0.1 : "any";
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      const sla_target = Number(target);
      if (targetOnly) await api.patch(`/tenants/${draft.id}`, { sla_target });
      else if (draft.id) await api.patch(`/tenants/${draft.id}`, { name: v.name.trim(), down_after: v.down_after, sla_target });
      else await api.post("/tenants", { name: v.name.trim(), slug: v.slug.trim(), down_after: v.down_after, sla_target });
      onSaved();
    } catch (x) {
      setErr(x);
      setBusy(false);
    }
  };
  return (
    <Modal title={targetOnly ? t("te.editTarget", { name: draft.name ?? "" }) : draft.id ? t("te.edit") : t("te.add")} onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <div className="form-grid">
          {!targetOnly && (
            <>
              <Field label={t("common.name")} required wide>
                {(id) => <input id={id} required value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} placeholder="PT Contoh Nusantara" />}
              </Field>
              <Field label={t("te.slug")} help={t("te.slugHelp")} required={!draft.id}>
                {(id) => <input id={id} required disabled={!!draft.id} pattern="[a-z0-9][a-z0-9\-]*" value={v.slug} onChange={(e) => setV({ ...v, slug: e.target.value.toLowerCase() })} />}
              </Field>
              <Field label={t("te.downAfter")}>
                {(id) => <input id={id} type="number" min={1} max={20} value={v.down_after} onChange={(e) => setV({ ...v, down_after: Number(e.target.value) })} />}
              </Field>
            </>
          )}
          <Field label={t("te.targetPct")} help={t("te.targetHelp")} required>
            {(id) => <input id={id} type="number" required min={90} max={100} step={step} value={target} onChange={(e) => setTarget(e.target.value)} />}
          </Field>
        </div>
        <ErrorNote error={err} />
        <FormActions>
          <button type="button" className="btn btn-quiet" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy}>
            {t("common.save")}
          </button>
        </FormActions>
      </form>
    </Modal>
  );
}
