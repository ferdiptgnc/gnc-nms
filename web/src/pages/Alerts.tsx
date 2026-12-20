import { Link } from "react-router-dom";
import { useState } from "react";
import { api, qs, type Alert } from "../api";
import { useAsync } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtDuration, fmtTime, since } from "../format";
import { Empty, ErrorNote, Loading, PageHead, SevBadge, Tabs, errText, useToast } from "../components/ui";
import { plainTitle } from "./dashboardData";

type View = "active" | "history";

export function Alerts() {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { scope, isStaff, tenant, me } = useSession();
  const [view, setView] = useState<View>("active");
  const list = useAsync(() => api.get<Alert[]>(`/alerts${qs({ ...scope, state: view === "active" ? "open" : "all", limit: 200 })}`), [scope, view]);
  useLive(["alert"], list.reload);
  const showTenant = isStaff && !tenant;

  const ack = async (a: Alert) => {
    try {
      const out = await api.post<Alert>(`/alerts/${a.id}/ack`);
      list.setData((list.data ?? []).map((x) => (x.id === a.id ? out : x)));
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };

  return (
    <div>
      <PageHead title={t("al.title")} />
      <Tabs<View>
        value={view}
        onChange={setView}
        items={[
          { id: "active", label: t("al.active") },
          { id: "history", label: t("al.history") },
        ]}
      />
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <Empty>{view === "active" ? t("al.empty") : t("al.emptyHistory")}</Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("col.severity")}</th>
                <th>{t("col.alert")}</th>
                {showTenant && <th>{t("common.tenant")}</th>}
                <th>{t("col.state")}</th>
                <th>{t("al.since")}</th>
                <th className="r">{t("al.duration")}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.data.map((a) => (
                <tr key={a.id} className={`al-${a.state}`}>
                  <td>
                    <SevBadge sev={a.severity} />
                  </td>
                  <td>
                    {a.device_id ? <Link to={`/devices/${a.device_id}`}>{plainTitle(a.title)}</Link> : plainTitle(a.title)}
                    {/* The body's later lines repeat the customer and time columns. */}
                    {a.details && <span className="sub">{a.details.split("\n", 1)[0]}</span>}
                  </td>
                  {showTenant && <td className="nowrap">{a.tenant_name}</td>}
                  <td>
                    {t(`al.state.${a.state}` as Key)}
                    {a.acked_by_email && <span className="sub">{t("al.ackedBy", { who: a.acked_by_email })}</span>}
                  </td>
                  <td className="nowrap">{fmtTime(a.started_at, locale)}</td>
                  <td className="r num nowrap">{fmtDuration(since(a.started_at, a.resolved_at), t)}</td>
                  <td className="r">
                    {a.state === "firing" && me?.can_ack && (
                      <button type="button" className="btn btn-small" onClick={() => void ack(a)}>
                        {t("al.ack")}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
