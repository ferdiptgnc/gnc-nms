import { useState, type FormEvent } from "react";
import { api, qs, type Rule, type Severity } from "../api";
import { useAsync } from "../hooks";
import { canEditTenant, useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { ConfirmDelete, Empty, ErrorNote, Field, Loading, Modal, PageHead, SevBadge, TenantSelect, errText, useToast } from "../components/ui";

const KINDS = ["device_down", "port_down", "cpu_high", "mem_high", "temp_high", "if_util_high", "if_errors", "icmp_loss", "icmp_rtt_high"];
const NO_THRESHOLD = new Set(["device_down", "port_down"]);

type Draft = { id?: number; tenant_id: number; name: string; kind: string; threshold: number; for_seconds: number; severity: Severity; tags: string; enabled: boolean };

export function Rules() {
  const { t } = useI18n();
  const toast = useToast();
  const { me, scope, isStaff, tenant, tenantName } = useSession();
  const list = useAsync(() => api.get<Rule[]>(`/rules${qs(scope)}`), [scope]);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [del, setDel] = useState<Rule | null>(null);
  const showTenant = isStaff && !tenant;

  const toggle = async (r: Rule) => {
    try {
      const out = await api.patch<Rule>(`/rules/${r.id}`, { ...r, enabled: !r.enabled });
      list.setData((list.data ?? []).map((x) => (x.id === r.id ? out : x)));
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };

  return (
    <div>
      <PageHead title={t("ru.title")}>
        {me?.can_edit && (
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => setDraft({ tenant_id: tenant, name: "", kind: "cpu_high", threshold: 90, for_seconds: 300, severity: "warning", tags: "", enabled: true })}
          >
            {t("ru.add")}
          </button>
        )}
      </PageHead>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <Empty>{t("ru.empty")}</Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("common.name")}</th>
                {showTenant && <th>{t("common.tenant")}</th>}
                <th>{t("ru.kind")}</th>
                <th className="r">{t("ru.threshold")}</th>
                <th className="r">{t("al.duration")}</th>
                <th>{t("ru.severity")}</th>
                <th>{t("ru.scope")}</th>
                <th>{t("common.enabled")}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.data.map((r) => {
                const editable = canEditTenant(me, r.tenant_id);
                return (
                  <tr key={r.id} className={r.enabled ? undefined : "row-off"}>
                    <td className="strong">{r.name}</td>
                    {showTenant && <td>{tenantName(r.tenant_id)}</td>}
                    <td>{t(`kind.${r.kind}` as Key)}</td>
                    <td className="r num">{NO_THRESHOLD.has(r.kind) ? "—" : r.params.threshold}</td>
                    <td className="r num">{r.params.for_seconds ? `${r.params.for_seconds} s` : "—"}</td>
                    <td>
                      <SevBadge sev={r.severity} />
                    </td>
                    <td>{r.scope.tags?.length ? t("ru.scopeTags", { tags: r.scope.tags.join(", ") }) : t("ru.scopeAll")}</td>
                    <td>
                      <label className="switch">
                        <input type="checkbox" checked={r.enabled} disabled={!editable} onChange={() => void toggle(r)} aria-label={`${t("common.enabled")} ${r.name}`} />
                        <span aria-hidden="true" />
                      </label>
                    </td>
                    <td className="r nowrap">
                      {editable && (
                        <>
                          <button
                            type="button"
                            className="btn btn-small btn-quiet"
                            onClick={() =>
                              setDraft({
                                id: r.id, tenant_id: r.tenant_id, name: r.name, kind: r.kind, threshold: r.params.threshold,
                                for_seconds: r.params.for_seconds, severity: r.severity, tags: (r.scope.tags ?? []).join(", "), enabled: r.enabled,
                              })
                            }
                          >
                            {t("common.edit")}
                          </button>
                          <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(r)}>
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
        <RuleForm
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
            await api.del(`/rules/${del.id}`);
            list.reload();
          }}
        />
      )}
    </div>
  );
}

function RuleForm({ draft, onClose, onSaved }: { draft: Draft; onClose: () => void; onSaved: () => void }) {
  const { t } = useI18n();
  const { isStaff, tenants } = useSession();
  const [v, setV] = useState(draft);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const set = <K extends keyof Draft>(k: K, x: Draft[K]) => setV((o) => ({ ...o, [k]: x }));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    const tags = v.tags.split(",").map((s) => s.trim()).filter(Boolean);
    const body = {
      tenant_id: v.tenant_id, name: v.name.trim(), kind: v.kind, severity: v.severity, enabled: v.enabled,
      params: { threshold: NO_THRESHOLD.has(v.kind) ? 0 : v.threshold, for_seconds: v.for_seconds },
      scope: { tags }, // always sent: PATCH decodes onto the stored rule, so an omitted list would be kept
    };
    try {
      if (v.id) await api.patch(`/rules/${v.id}`, body);
      else await api.post("/rules", body);
      onSaved();
    } catch (x) {
      setErr(x);
      setBusy(false);
    }
  };

  return (
    <Modal title={v.id ? t("ru.edit") : t("ru.add")} onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <div className="form-grid">
          {isStaff && !v.id && (
            <Field label={t("common.tenant")} wide>
              {(id) => <TenantSelect id={id} value={v.tenant_id} tenants={tenants} onChange={(x) => set("tenant_id", x)} />}
            </Field>
          )}
          <Field label={t("common.name")} wide>
            {(id) => <input id={id} required value={v.name} onChange={(e) => set("name", e.target.value)} />}
          </Field>
          <Field label={t("ru.kind")}>
            {(id) => (
              <select id={id} value={v.kind} onChange={(e) => set("kind", e.target.value)}>
                {KINDS.map((k) => (
                  <option key={k} value={k}>
                    {t(`kind.${k}` as Key)}
                  </option>
                ))}
              </select>
            )}
          </Field>
          {!NO_THRESHOLD.has(v.kind) && (
            <Field label={t("ru.threshold")}>
              {(id) => <input id={id} type="number" min={0} step="any" required value={v.threshold} onChange={(e) => set("threshold", Number(e.target.value))} />}
            </Field>
          )}
          <Field label={t("ru.for")} help={t("ru.forHelp")}>
            {(id) => <input id={id} type="number" min={0} max={86400} value={v.for_seconds} onChange={(e) => set("for_seconds", Number(e.target.value))} />}
          </Field>
          <Field label={t("ru.severity")}>
            {(id) => (
              <select id={id} value={v.severity} onChange={(e) => set("severity", e.target.value as Severity)}>
                {(["critical", "warning", "info"] as const).map((s) => (
                  <option key={s} value={s}>
                    {t(`sev.${s}`)}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <Field label={t("ru.tags")} help={t("ru.tagsHelp")} wide>
            {(id) => <input id={id} value={v.tags} onChange={(e) => set("tags", e.target.value)} />}
          </Field>
          <label className="check field-wide">
            <input type="checkbox" checked={v.enabled} onChange={(e) => set("enabled", e.target.checked)} />
            {t("common.enabled")}
          </label>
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
