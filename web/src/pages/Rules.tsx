import { useState, type FormEvent } from "react";
import { api, qs, type DevicePoller, type Rule, type Severity } from "../api";
import { useAsync } from "../hooks";
import { canEditTenant, useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { ruleCondition, ruleFields, ruleOps, thresholdDefault } from "../components/pollerData";
import { RuleTemplates } from "../components/RuleTemplates";
import { ConfirmDelete, Empty, ErrorNote, Field, Loading, Modal, PageHead, SevBadge, TenantSelect, errText, useToast } from "../components/ui";

const KINDS = ["device_down", "port_down", "cpu_high", "mem_high", "temp_high", "if_util_high", "if_errors", "icmp_loss", "icmp_rtt_high", "poller_value", "dhcp_pool_usage"];
const NO_THRESHOLD = new Set(["device_down", "port_down"]);

type Draft = {
  id?: number; tenant_id: number; name: string; kind: string; threshold: number; for_seconds: number; severity: Severity; tags: string; enabled: boolean;
  poller: string; field: string; op: string; value: string; // poller_value only
};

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

  const add = me?.can_edit && (
    <button
      type="button"
      className="btn btn-primary"
      onClick={() =>
        setDraft({ tenant_id: tenant, name: "", kind: "cpu_high", threshold: 90, for_seconds: 300, severity: "warning", tags: "", enabled: true, poller: "", field: "", op: ">", value: "" })
      }
    >
      {t("ru.add")}
    </button>
  );

  return (
    <div>
      <PageHead title={t("ru.title")}>{list.data?.length ? add : null}</PageHead>
      {tenant !== 0 && <RuleTemplates rules={list.data} onChange={list.reload} />}
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <Empty action={add}>{t("ru.empty")}</Empty>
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
                    <td className="strong">
                      {r.name}
                      {r.template && (
                        <>
                          {" "}
                          <span className="tag" title={r.template}>
                            {t("ru.templateTag")}
                          </span>
                        </>
                      )}
                    </td>
                    {showTenant && <td>{tenantName(r.tenant_id)}</td>}
                    <td>{t(`kind.${r.kind}` as Key)}</td>
                    <td className={r.kind === "poller_value" ? "r mono" : "r num"}>{r.kind === "poller_value" ? ruleCondition(r.params) : NO_THRESHOLD.has(r.kind) ? "—" : r.kind === "dhcp_pool_usage" ? `${r.params.threshold}%` : r.params.threshold}</td>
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
                                poller: r.params.poller ?? "", field: r.params.field ?? "", op: r.params.op ?? ">", value: r.params.value ?? "",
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
  const pollerRule = v.kind === "poller_value";
  const poolRule = v.kind === "dhcp_pool_usage";
  const available = useAsync(
    () => (pollerRule && v.tenant_id ? api.get<DevicePoller[]>(`/pollers/available${qs({ tenant: v.tenant_id })}`) : Promise.resolve([])),
    [pollerRule, v.tenant_id],
  );
  const poller = (available.data ?? []).find((p) => p.key === v.poller);
  const fields = poller ? ruleFields(poller) : [];
  const field = fields.find((f) => f.name === v.field);
  // A rule whose poller no longer runs here keeps its stored kind of comparison.
  const enumField = field ? field.type === "enum" : v.value !== "";
  const ops = enumField ? ["==", "!="] : ruleOps(field);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    const tags = v.tags.split(",").map((s) => s.trim()).filter(Boolean);
    const body = {
      tenant_id: v.tenant_id, name: v.name.trim(), kind: v.kind, severity: v.severity, enabled: v.enabled,
      params: pollerRule
        ? { threshold: enumField ? 0 : v.threshold, for_seconds: v.for_seconds, poller: v.poller, field: v.field, op: v.op, value: enumField ? v.value : undefined }
        : { threshold: NO_THRESHOLD.has(v.kind) ? 0 : v.threshold, for_seconds: v.for_seconds },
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
              <select id={id} value={v.kind} onChange={(e) => setV((o) => ({ ...o, kind: e.target.value, threshold: thresholdDefault(e.target.value, o.threshold) }))}>
                {KINDS.map((k) => (
                  <option key={k} value={k}>
                    {t(`kind.${k}` as Key)}
                  </option>
                ))}
              </select>
            )}
          </Field>
          {pollerRule && (
            <>
              <Field label={t("ru.poller")} wide>
                {(id) => (
                  <>
                    <select id={id} required value={v.poller} onChange={(e) => setV((o) => ({ ...o, poller: e.target.value, field: "", value: "" }))}>
                      <option value="" disabled>
                        {t("ru.pick")}
                      </option>
                      {v.poller && !poller && available.data && <option value={v.poller}>{t("ru.gone", { key: v.poller })}</option>}
                      {(available.data ?? []).map((p) => (
                        <option key={p.key} value={p.key}>
                          {p.name}
                        </option>
                      ))}
                    </select>
                    {available.data?.length === 0 && <small>{t("ru.noPollers")}</small>}
                  </>
                )}
              </Field>
              <Field label={t("ru.field")}>
                {(id) => (
                  <select
                    id={id}
                    required
                    value={v.field}
                    onChange={(e) => {
                      const f = fields.find((x) => x.name === e.target.value);
                      setV((o) => ({ ...o, field: e.target.value, value: "", op: ruleOps(f).includes(o.op) ? o.op : ruleOps(f)[0] }));
                    }}
                  >
                    <option value="" disabled>
                      {t("ru.pick")}
                    </option>
                    {v.field && !field && <option value={v.field}>{v.field}</option>}
                    {fields.map((f) => (
                      <option key={f.name} value={f.name}>
                        {f.unit ? `${f.name} (${f.unit})` : f.name}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
              <Field label={t("ru.op")}>
                {(id) => (
                  <select id={id} value={v.op} onChange={(e) => set("op", e.target.value)}>
                    {ops.map((o) => (
                      <option key={o} value={o}>
                        {o}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
              {enumField ? (
                <Field label={t("ru.value")}>
                  {(id) => (
                    <select id={id} required value={v.value} onChange={(e) => set("value", e.target.value)}>
                      <option value="" disabled>
                        {t("ru.pick")}
                      </option>
                      {(field?.enum_labels ?? (v.value ? [v.value] : [])).map((l) => (
                        <option key={l} value={l}>
                          {l}
                        </option>
                      ))}
                    </select>
                  )}
                </Field>
              ) : (
                <Field label={t("ru.value")}>
                  {(id) => <input id={id} type="number" step="any" required value={v.threshold} onChange={(e) => set("threshold", Number(e.target.value))} />}
                </Field>
              )}
            </>
          )}
          {!NO_THRESHOLD.has(v.kind) && !pollerRule && (
            <Field label={t(poolRule ? "ru.thresholdPct" : "ru.threshold")}>
              {(id) => <input id={id} type="number" min={poolRule ? 1 : 0} max={poolRule ? 100 : undefined} step="any" required value={v.threshold} onChange={(e) => set("threshold", Number(e.target.value))} />}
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
