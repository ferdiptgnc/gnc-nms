import type { CSSProperties } from "react";
import { Link } from "react-router-dom";
import { api, qs, type Alert, type Dashboard as Dash, type Device, type Status } from "../api";
import { useAsync } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtBps, fmtDuration, fmtTime, since } from "../format";
import { Empty, ErrorNote, Led, Loading, SevBadge, StatusBadge, errText, reasonText, useToast } from "../components/ui";
import { eventLed, groupEvents, needsAction, plainTitle, rackSites, type ActionRow, type Site } from "./dashboardData";

// Problems first in the status sentence; healthy devices last.
const ORDER: Status[] = ["down", "unreachable", "flapping", "warning", "unknown", "up"];

export function Dashboard() {
  const { t, locale } = useI18n();
  const toast = useToast();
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
  const showTenant = isStaff && !tenant;
  const rows = needsAction(alerts.data ?? [], devices.data ?? []);
  const log = groupEvents(d.events).slice(0, 10);
  const canAck = !!me?.can_ack;

  const ack = async (a: Alert) => {
    try {
      await api.post<Alert>(`/alerts/${a.id}/ack`);
      alerts.reload();
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };

  return (
    <div className="dash">
      <header className="dash-head">
        <h1>{t("dash.title")}</h1>
        {total > 0 && <StatusLine counts={d.devices} alerts={d.alerts} total={total} />}
      </header>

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
        devices.data && (
          <section className="rack" aria-label={t("dash.rack")}>
            {rackSites(devices.data).map((s) => (
              <Plate key={s.key} site={s} showTenant={showTenant} />
            ))}
          </section>
        )
      )}

      <div className="dash-cols">
        <div>
          <section className="dash-section">
            <h2>{t("dash.problems")}</h2>
            {rows.length === 0 ? (
              <p className="all-good">
                <Led status="up" />
                {t("dash.allGood")}
              </p>
            ) : (
              <ActionTable rows={rows.slice(0, 12)} showTenant={showTenant} canAck={canAck} onAck={ack} />
            )}
          </section>

          <section className="dash-section">
            <h2>{t("dash.topPorts")}</h2>
            {d.top_ports.length === 0 ? (
              <p className="muted">{t("dash.noPorts")}</p>
            ) : (
              <div className="table-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      <th>{t("col.port")}</th>
                      <th className="r">{t("col.in")}</th>
                      <th className="r">{t("col.out")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {d.top_ports.slice(0, 8).map((p) => (
                      <tr key={p.id}>
                        <td>
                          <Link to={`/devices/${p.device_id}?tab=ports&port=${p.if_index}`}>
                            <span className="mono">{p.name}</span>
                          </Link>
                          <span className="sub">{p.device_name}</span>
                        </td>
                        <td className="r num">{fmtBps(p.in_bps)}</td>
                        <td className="r num">{fmtBps(p.out_bps)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </div>

        <section className="dash-section">
          <h2>{t("dash.events")}</h2>
          {log.length === 0 ? (
            <p className="muted">{t("dash.noEvents")}</p>
          ) : (
            <ol className="log">
              {log.map((g) => (
                <li key={g.key}>
                  <time dateTime={g.at} title={fmtTime(g.at, locale)}>
                    {fmtTime(g.at, locale, false)}
                  </time>
                  <div>
                    <p className="log-msg">
                      <Led status={eventLed(g.kind)} />
                      <span>{plainTitle(g.message)}</span>
                    </p>
                    {g.devices.length > 0 && (
                      <p className="log-devs">
                        {g.devices.map((x) => (
                          <Link key={x.id} to={`/devices/${x.id}`}>
                            {x.name}
                          </Link>
                        ))}
                      </p>
                    )}
                  </div>
                </li>
              ))}
            </ol>
          )}
        </section>
      </div>
    </div>
  );
}

/** "6 perangkat: 1 down, 5 up. 1 alert aktif." Each count links to its filtered list. */
function StatusLine({ counts, alerts, total }: { counts: Record<string, number>; alerts: Record<string, number>; total: number }) {
  const { t } = useI18n();
  const parts = ORDER.filter((s) => counts[s]);
  const open = (alerts.critical ?? 0) + (alerts.warning ?? 0) + (alerts.info ?? 0);
  return (
    <p className="status-line">
      <span>{t("dash.devices", { n: total })}:</span>
      {parts.map((s, i) => (
        <span key={s}>
          <Link to={`/devices?status=${s}`}>
            <Led status={s} />
            {counts[s]} {t(`status.${s}` as Key).toLowerCase()}
          </Link>
          {i < parts.length - 1 ? "," : "."}
        </span>
      ))}
      {open > 0 ? (
        <span>
          <Link to="/alerts">
            <Led status={alerts.critical ? "down" : "warning"} />
            {t("dash.openAlerts", { n: open })}
          </Link>
          .
        </span>
      ) : (
        <span>{t("dash.noOpenAlerts")}.</span>
      )}
    </p>
  );
}

/** One faceplate per customer site; one port per device. */
function Plate({ site, showTenant }: { site: Site; showTenant: boolean }) {
  const { t } = useI18n();
  const name = site.location || t("dash.noLocation");
  return (
    <div className="plate" role="group" aria-label={showTenant ? `${name}, ${site.tenantName}` : name} style={{ "--ports": Math.min(site.ports.length, 8) } as CSSProperties}>
      <div className="plate-head">
        <span className="plate-site">{name}</span>
        <span className={site.up < site.total ? "plate-count bad" : "plate-count"}>{t("dash.siteUp", { up: site.up, total: site.total })}</span>
        {showTenant && <span className="plate-tenant">{site.tenantName}</span>}
      </div>
      <ul className="plate-ports">
        {site.ports.map((d) => (
          <li key={d.id}>
            <Port d={d} />
          </li>
        ))}
      </ul>
    </div>
  );
}

function Port({ d }: { d: Device }) {
  const { t } = useI18n();
  const status: Status = d.disabled ? "unknown" : d.status;
  const word = d.disabled ? t("dash.disabled") : t(`status.${status}` as Key);
  const why = reasonText(d.status_reason, t);
  return (
    <Link
      to={`/devices/${d.id}`}
      className={d.disabled ? "port port-off" : "port"}
      aria-label={t("dash.port", { host: d.hostname, ip: d.ip, status: word })}
      title={why ? `${d.hostname}\n${why}` : d.hostname}
    >
      <span className="port-face" aria-hidden="true">
        <span className="jack" />
        <Led status={status} />
      </span>
      <span className="label" aria-hidden="true">
        <span>{d.hostname}</span>
        {status === "up" ? <span className="label-ip">{d.ip}</span> : <span className={`status st-${status}`}>{word}</span>}
      </span>
    </Link>
  );
}

/** Needs-action rows: status, device, problem, and the acknowledge action. */
function ActionTable({ rows, showTenant, canAck, onAck }: { rows: ActionRow[]; showTenant: boolean; canAck: boolean; onAck: (a: Alert) => void }) {
  const { t } = useI18n();
  return (
    <ul className="actions">
      {rows.map((r) => {
        const dev = r.device;
        const problem = (dev && dev.status !== "up" && reasonText(dev.status_reason, t)) || (r.alert ? r.title : "");
        return (
          <li key={r.key} className="action">
            <span className="action-status">{dev ? <StatusBadge status={dev.status} /> : r.alert && <SevBadge sev={r.alert.severity} />}</span>
            <span className="action-host">
              {dev ? <Link to={`/devices/${dev.id}`}>{dev.hostname}</Link> : <span>{r.alert?.device_name ?? "—"}</span>}
              <span className="sub">
                {dev && <span className="mono">{dev.ip}</span>}
                {showTenant && <span>{dev?.tenant_name ?? r.alert?.tenant_name}</span>}
              </span>
            </span>
            <span className="action-problem">
              <span className="problem">
                {dev && r.alert && <SevBadge sev={r.alert.severity} />}
                <span>{problem}</span>
              </span>
              {r.alert && (
                <span className="sub">
                  <span>{t("dash.since", { v: fmtDuration(since(r.alert.started_at), t) })}</span>
                  {r.alert.state === "acknowledged" && <span>{t("al.ackedBy", { who: r.alert.acked_by_email ?? "" })}</span>}
                </span>
              )}
            </span>
            {canAck && (
              <span className="action-act">
                {r.alert?.state === "firing" && (
                  <button type="button" className="btn btn-small" onClick={() => onAck(r.alert!)}>
                    {t("al.ack")}
                  </button>
                )}
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
}
