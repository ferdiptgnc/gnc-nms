import { useState, type FormEvent } from "react";
import { api, type Tenant } from "../api";
import { useAsync } from "../hooks";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtTime } from "../format";
import { IconPlus } from "../components/icons";
import { ConfirmDelete, Empty, ErrorNote, Field, FormActions, Loading, Modal, PageHead, useToast } from "../components/ui";

export function Tenants() {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { me, refresh } = useSession();
  const list = useAsync(() => api.get<Tenant[]>("/tenants"), []);
  const [draft, setDraft] = useState<Partial<Tenant> | null>(null);
  const [del, setDel] = useState<Tenant | null>(null);
  const admin = me?.user.role === "platform_admin";
  const saved = () => {
    setDraft(null);
    list.reload();
    void refresh();
    toast(t("common.saved"));
  };
  const add = admin && (
    <button type="button" className="btn btn-primary" onClick={() => setDraft({ name: "", slug: "", down_after: 3 })}>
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
                  <td>{fmtTime(x.created_at, locale)}</td>
                  <td className="r nowrap">
                    {admin && (
                      <>
                        <button type="button" className="btn btn-small btn-quiet" onClick={() => setDraft(x)}>
                          {t("common.edit")}
                        </button>
                        <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(x)}>
                          {t("common.delete")}
                        </button>
                      </>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {draft && <TenantForm draft={draft} onClose={() => setDraft(null)} onSaved={saved} />}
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

function TenantForm({ draft, onClose, onSaved }: { draft: Partial<Tenant>; onClose: () => void; onSaved: () => void }) {
  const { t } = useI18n();
  const [v, setV] = useState({ name: draft.name ?? "", slug: draft.slug ?? "", down_after: draft.down_after ?? 3 });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      if (draft.id) await api.patch(`/tenants/${draft.id}`, { name: v.name.trim(), down_after: v.down_after });
      else await api.post("/tenants", { name: v.name.trim(), slug: v.slug.trim(), down_after: v.down_after });
      onSaved();
    } catch (x) {
      setErr(x);
      setBusy(false);
    }
  };
  return (
    <Modal title={draft.id ? t("te.edit") : t("te.add")} onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <div className="form-grid">
          <Field label={t("common.name")} required wide>
            {(id) => <input id={id} required value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} placeholder="PT Contoh Nusantara" />}
          </Field>
          <Field label={t("te.slug")} help={t("te.slugHelp")} required={!draft.id}>
            {(id) => <input id={id} required disabled={!!draft.id} pattern="[a-z0-9][a-z0-9\-]*" value={v.slug} onChange={(e) => setV({ ...v, slug: e.target.value.toLowerCase() })} />}
          </Field>
          <Field label={t("te.downAfter")}>
            {(id) => <input id={id} type="number" min={1} max={20} value={v.down_after} onChange={(e) => setV({ ...v, down_after: Number(e.target.value) })} />}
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
