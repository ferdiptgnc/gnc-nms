import { Link } from "react-router-dom";
import { api, qs, type Alert, type Dashboard as Dash, type Device, type Status } from "../api";
import { useAsync } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtAgo, fmtBps, fmtDuration, fmtTime, since } from "../format";
import { Empty, ErrorNote, Loading, PageHead, SevBadge, StatusBadge } from "../components/ui";

// Problems first so the eye lands on them; healthy devices fill the rest.
const ORDER: Status[] = ["down", "unreachable", "flapping", "warning", "unknown", "up"];
const RANK = new Map(ORDER.map((s, i) => [s, i]));

export function Dashboard() {
  const { t, locale } = useI18n();
  const { scope, isStaff, tenant, me } = useSession();
  const dash = useAsync(() => api.get<Dash>(`/dashboard${qs(scope)}`), [scope]);
  const devices = useAsync(() => api.get<Device[]>(`/devices${qs(scope)}`), [scope]);
  const alerts = useAsync(() => api.get<Alert[]>(`/alerts${qs({ ...scope, state: "open", limit: 50 })}`), [scope]);
  useLive(["device", "alert"], () => {
    dash.reload();
    devices.reload();
    alerts.reload();
  });

  if (dash.error) return <ErrorNote error={dash.error} onRetry={dash.reload} />;
  if (!dash.data) return <Loading />;
  const d = dash.data;
  const total = ORDER.reduce((n, s) => n + (d.devices[s] ?? 0), 0);
  const openAlerts = (d.alerts.critical ?? 0) + (d.alerts.warning ?? 0) + (d.alerts.info ?? 0);
  const showTenant = isStaff && !tenant;

  const problems = (devices.data ?? [])
    .filter((x) => x.status !== "up" && !x.disabled)
    .sort((a, b) => (RANK.get(a.status)! - RANK.get(b.status)!) || a.hostname.localeCompare(b.hostname));

  return (
    <div className="dash">
      <PageHead title={t("dash.title")} sub={t("dash.monitored", { n: total })} />

      {total === 0 ? (
        <Empty
          action={
            me?.can_edit && (
              <Link className="btn btn-primary" to="/devices/new">
                {t("dev.add")}
              </Link>
            )
          }
        >
          {t("dash.noDevices")} {t("dash.noDevicesHint")}
        </Empty>
      ) : (
        <section className="health" aria-label={t("dash.title")}>
          <div className="ribbon" role="img" aria-label={ORDER.map((s) => `${t(`status.${s}` as Key)} ${d.devices[s] ?? 0}`).join(", ")}>
            {ORDER.map((s) => (d.devices[s] ? <span key={s} className={`seg-${s}`} style={{ flexGrow: d.devices[s] }} /> : null))}
          </div>
          <div className="health-figures">
            {ORDER.filter((s) => d.devices[s] || s === "up" || s === "down").map((s) => (
              <Link key={s} to={`/devices?status=${s}`} className={`figure fig-${s}${d.devices[s] ? "" : " zero"}`}>
                <span className="figure-num">{d.devices[s] ?? 0}</span>
                <span className="figure-label">{t(`status.${s}` as Key)}</span>
              </Link>
            ))}
            <Link to="/alerts" className={`figure fig-alerts${openAlerts ? "" : " zero"}`}>
              <span className="figure-num">{openAlerts}</span>
              <span className="figure-label">{t("nav.alerts")}</span>
            </Link>
          </div>
        </section>
      )}

      <div className="dash-grid">
        <section className="panel attention">
          <h2>{t("dash.problems")}</h2>
          {problems.length === 0 && (alerts.data ?? []).length === 0 ? (
            <p className="all-good">{t("dash.allGood")}</p>
          ) : (
            <>
              {(alerts.data ?? []).length > 0 && (
                <ul className="list">
                  {(alerts.data ?? []).slice(0, 12).map((a) => (
                    <li key={`a${a.id}`} className="row">
                      <SevBadge sev={a.severity} />
                      <div className="row-main">
                        {a.device_id ? <Link to={`/devices/${a.device_id}`}>{a.title}</Link> : <span>{a.title}</span>}
                        <span className="row-meta">
                          {showTenant && <span>{a.tenant_name}</span>}
                          <span>{fmtDuration(since(a.started_at), t)}</span>
                          {a.state === "acknowledged" && <span>{t("al.ackedBy", { who: a.acked_by_email ?? "" })}</span>}
                        </span>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
              {problems.length > 0 && (
                <ul className="list">
                  {problems.slice(0, 20).map((x) => (
                    <li key={`d${x.id}`} className="row">
                      <StatusBadge status={x.status} reason={x.status_reason} />
                      <div className="row-main">
                        <Link to={`/devices/${x.id}`}>{x.hostname}</Link>
                        <span className="row-meta">
                          <span className="num">{x.ip}</span>
                          {showTenant && <span>{x.tenant_name}</span>}
                          <span>{fmtAgo(x.last_polled_at, t)}</span>
                        </span>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </section>

        <div className="dash-side">
          <section className="panel">
            <h2>{t("dash.topPorts")}</h2>
            {d.top_ports.length === 0 ? (
              <p className="muted">{t("dash.noPorts")}</p>
            ) : (
              <table className="table compact">
                <thead>
                  <tr>
                    <th>{t("col.port")}</th>
                    <th className="r">{t("col.in")}</th>
                    <th className="r">{t("col.out")}</th>
                  </tr>
                </thead>
                <tbody>
                  {d.top_ports.map((p) => (
                    <tr key={p.id}>
                      <td>
                        <Link to={`/devices/${p.device_id}?tab=ports&port=${p.if_index}`}>{p.device_name}</Link>
                        <span className="sub">{p.name}</span>
                      </td>
                      <td className="r num">{fmtBps(p.in_bps)}</td>
                      <td className="r num">{fmtBps(p.out_bps)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>
          <section className="panel">
            <h2>{t("dash.events")}</h2>
            {d.events.length === 0 ? (
              <p className="muted">{t("dash.noEvents")}</p>
            ) : (
              <ol className="timeline">
                {d.events.slice(0, 12).map((e) => (
                  <li key={e.id} className={`ev ev-${e.kind}`}>
                    <time className="num">{fmtTime(e.created_at, locale)}</time>
                    <span>
                      {e.device_id && e.device_name ? <Link to={`/devices/${e.device_id}`}>{e.device_name}</Link> : null} {e.message}
                    </span>
                  </li>
                ))}
              </ol>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
