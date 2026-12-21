// The ready-made rules of the poller packs for the tenant picked in the
// header. Switching one on creates an ordinary rule, which the rule list
// below shows with a "siap pakai" tag and can edit like any other.
import { useState } from "react";
import { api, type Rule, type RuleTemplate } from "../api";
import { useAsync } from "../hooks";
import { canEditTenant, useSession } from "../session";
import { useI18n } from "../i18n";
import { templateCondition } from "./pollerData";
import { ErrorNote, Loading, SevBadge, errText, useToast } from "./ui";

export function RuleTemplates({ rules, onChange }: { rules: Rule[] | undefined; onChange: () => void }) {
  const { t } = useI18n();
  const toast = useToast();
  const { me, tenant } = useSession();
  // Reload when the rule list changes: deleting a rule frees its template.
  const stamp = (rules ?? []).map((r) => `${r.id}:${r.enabled}`).join(",");
  const list = useAsync(() => api.get<RuleTemplate[]>(`/rules/templates?tenant=${tenant}`), [tenant, stamp]);
  const [busy, setBusy] = useState("");
  const editable = canEditTenant(me, tenant);

  const toggle = async (tpl: RuleTemplate) => {
    setBusy(tpl.key);
    try {
      const out = await api.put<RuleTemplate>(`/rules/templates/${encodeURIComponent(tpl.key)}`, { tenant_id: tenant, enabled: !tpl.enabled });
      list.setData((list.data ?? []).map((x) => (x.key === out.key ? out : x)));
      onChange();
    } catch (e) {
      toast(errText(e, t), "err");
    } finally {
      setBusy("");
    }
  };

  return (
    <section className="panel ru-templates" aria-labelledby="ru-templates-title">
      <h2 id="ru-templates-title">{t("ru.templates")}</h2>
      <p className="muted ru-templates-help">{t("ru.templatesHelp")}</p>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <p className="muted">{t("ru.templatesEmpty")}</p>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("common.name")}</th>
                <th>{t("ru.poller")}</th>
                <th>{t("ru.kind")}</th>
                <th>{t("ru.severity")}</th>
                <th>{t("common.enabled")}</th>
              </tr>
            </thead>
            <tbody>
              {list.data.map((tpl) => (
                <tr key={tpl.key} className={tpl.enabled ? undefined : "row-off"}>
                  <td className="strong">{tpl.name}</td>
                  <td>{tpl.poller_name}</td>
                  <td className="mono">{templateCondition(tpl, t)}</td>
                  <td>
                    <SevBadge sev={tpl.severity} />
                  </td>
                  <td>
                    {editable ? (
                      <label className="switch">
                        <input
                          type="checkbox"
                          checked={tpl.enabled}
                          disabled={busy === tpl.key}
                          onChange={() => void toggle(tpl)}
                          aria-label={`${t("common.enabled")} ${tpl.name}`}
                        />
                        <span aria-hidden="true" />
                      </label>
                    ) : tpl.enabled ? (
                      t("common.enabled")
                    ) : (
                      t("common.disabled")
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
