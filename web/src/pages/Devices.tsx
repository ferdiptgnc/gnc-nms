import { Link, useSearchParams } from "react-router-dom";
import { useEffect, useState } from "react";
import { api, qs, type Device } from "../api";
import { useAsync } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtAgo, fmtDuration, fmtNum } from "../format";
import { Empty, ErrorNote, Led, Loading, PageHead, StatusBadge } from "../components/ui";

const STATUSES = ["down", "unreachable", "flapping", "warning", "unknown", "up"];

export function Devices() {
  const { t } = useI18n();
  const { scope, isStaff, tenant, me } = useSession();
  const [params, setParams] = useSearchParams();
  const status = params.get("status") ?? "";
  const [q, setQ] = useState(params.get("q") ?? "");
  const [query, setQuery] = useState(q);
  useEffect(() => {
    const id = window.setTimeout(() => setQuery(q.trim()), 250);
    return () => window.clearTimeout(id);
  }, [q]);
  const list = useAsync(() => api.get<Device[]>(`/devices${qs({ ...scope, status, q: query })}`), [scope, status, query]);
  useLive(["device"], list.reload);
  const showTenant = isStaff && !tenant;

  const setStatus = (s: string) => {
    const next = new URLSearchParams(params);
    if (s) next.set("status", s);
    else next.delete("status");
    setParams(next, { replace: true });
  };

  return (
    <div>
      <PageHead title={t("dev.title")} sub={list.data && t("dev.count", { n: list.data.length })}>
        {me?.can_edit && (
          <Link className="btn btn-primary" to="/devices/new">
            {t("dev.add")}
          </Link>
        )}
      </PageHead>
      <div className="filters">
        <input type="search" className="search" placeholder={t("dev.search")} aria-label={t("dev.search")} value={q} onChange={(e) => setQ(e.target.value)} />
        <div className="seg" role="group" aria-label={t("col.status")}>
          <button type="button" aria-pressed={!status} className={!status ? "on" : ""} onClick={() => setStatus("")}>
            {t("dev.allStatus")}
          </button>
          {STATUSES.map((s) => (
            <button key={s} type="button" aria-pressed={status === s} className={status === s ? "on" : ""} onClick={() => setStatus(s)}>
              <Led status={s} />
              {t(`status.${s}` as Key)}
            </button>
          ))}
        </div>
      </div>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : list.data.length === 0 ? (
        <Empty>{t("dev.empty")}</Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("col.status")}</th>
                <th>{t("col.host")}</th>
                {showTenant && <th>{t("common.tenant")}</th>}
                <th>{t("col.ip")}</th>
                <th>{t("col.model")}</th>
                <th>{t("col.location")}</th>
                <th className="r">{t("col.uptime")}</th>
                <th className="r">{t("col.rtt")}</th>
                <th>{t("col.lastPoll")}</th>
              </tr>
            </thead>
            <tbody>
              {list.data.map((d) => (
                <tr key={d.id} className={d.disabled ? "row-off" : undefined}>
                  <td>
                    <StatusBadge status={d.status} reason={d.status_reason} />
                  </td>
                  <td className="nowrap">
                    <Link to={`/devices/${d.id}`} className="strong">
                      {d.hostname}
                    </Link>
                    {d.disabled && <span className="sub">{t("dash.disabled")}</span>}
                  </td>
                  {showTenant && <td>{d.tenant_name}</td>}
                  <td className="mono">{d.ip}</td>
                  <td>
                    {[d.vendor, d.model].filter(Boolean).join(" ") || "—"}
                    {d.version && <span className="sub">{d.os ? `${d.os} ${d.version}` : d.version}</span>}
                  </td>
                  <td>{d.location || "—"}</td>
                  <td className="r num">{d.uptime_s ? fmtDuration(d.uptime_s, t) : "—"}</td>
                  <td className="r num">{d.icmp_rtt_ms ? `${fmtNum(d.icmp_rtt_ms)} ms` : "—"}</td>
                  <td>{fmtAgo(d.last_polled_at, t)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
