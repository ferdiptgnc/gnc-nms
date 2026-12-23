// Ringkasan: the status strip, the network map, the alerts to act on and the
// capacity forecast.
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, qs, type Alert, type ApiError, type Availability, type Dashboard as Dash, type Forecasts, type TenantAvailability, type Topology } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { AlertRow, useAck } from "../components/AlertRow";
import { Achieved } from "../components/Availability";
import { DayBars } from "../components/DayBars";
import { ForecastHeadline } from "../components/ForecastHeadline";
import { ForecastSpark } from "../components/ForecastSpark";
import { fmtClock, fmtDuration } from "../format";
import { IconAlertTriangle, IconArrowsMaximize, IconCircleCheck, IconDeviceTv } from "../components/icons";
import { mapModes, type MapMode } from "../components/map/mapModel";
import { NetworkMap, type MapSelection } from "../components/map/NetworkMap";
import { Empty, ErrorNote, Loading, PageHead, Panel, Segmented, StatusStrip } from "../components/ui";
import { availabilityRows, needsAction, stripItems } from "./dashboardData";
import { forecastRate, forecastState, forecastTitle } from "./forecastData";
import { fmtTarget, monthName } from "./reportData";

/** Alerts shown in "Perlu tindakan"; the rest are behind "Semua alert". */
const SHOWN = 8;
/** Forecasts shown in "Prediksi kapasitas", the soonest first. */
const FORECASTS_SHOWN = 5;

export function Dashboard() {
  const { t, locale } = useI18n();
  const { scope, isStaff, tenant, tenantName, me } = useSession();
  const dash = useAsync(() => api.get<Dash>(`/dashboard${qs(scope)}`), [scope]);
  // The API's maximum, so that the count of acknowledged alerts is complete.
  const alerts = useAsync(() => api.get<Alert[]>(`/alerts${qs({ ...scope, state: "open", limit: 1000 })}`), [scope]);
  const topo = useAsync(() => api.get<Topology>(`/topology${qs(scope)}`), [scope]);
  const reload = () => {
    dash.reload();
    alerts.reload();
    topo.reload();
  };
  useLive(["device", "alert"], reload);
  // The availability and forecast panels follow the interval only: their figures
  // move slowly, and the interval also brings in a new month or forecast run.
  const [polls, setPolls] = useState(0);
  useInterval(() => {
    reload();
    setPolls((n) => n + 1);
  }, 60_000);
  const updated = useMemo(() => new Date().toISOString(), [dash.data]);

  const head = (sub?: string) => (
    <PageHead title={t("dash.title")} sub={sub}>
      <Link className="btn" to={`/noc${qs({ pelanggan: tenant })}`}>
        <IconDeviceTv />
        {t("dash.noc")}
      </Link>
    </PageHead>
  );
  const d = dash.data;
  if (!d || (!alerts.data && !alerts.error)) {
    return (
      <>
        {head()}
        {dash.error ? <ErrorNote error={dash.error} onRetry={dash.reload} /> : <Loading />}
      </>
    );
  }

  const total = Object.values(d.devices).reduce((n, v) => n + v, 0);
  if (total === 0) {
    return (
      <>
        {head()}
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
      </>
    );
  }

  const summary =
    topo.data &&
    t("dash.summary", {
      n: total,
      m: topo.data.sites.length,
      scope: isStaff && !tenant ? t("dash.allTenants") : tenantName(tenant),
      time: fmtClock(updated, locale),
    });
  const strip = stripItems(d, alerts.error ? undefined : alerts.data, locale).map((i) => ({
    ...i,
    value: i.below ? <Achieved value={i.below.achieved} target={i.below.target} /> : i.value,
    label: t(i.label, i.labelVars),
    note: i.note && t(i.note.key, i.note.vars),
    icon: i.key === "alerts" ? <IconAlertTriangle /> : i.key === "availability" ? <IconCircleCheck /> : undefined,
    // Its note is the longest of the strip and stays on one line.
    wide: i.key === "availability",
  }));

  return (
    <div className="dash">
      {head(summary)}
      <ErrorNote error={dash.error ?? alerts.error} onRetry={reload} />
      <StatusStrip items={strip} />
      <div className="dash-cols">
        <div className="dash-main">
          <MapPanel topology={topo.data} error={topo.error} onRetry={topo.reload} />
          <AvailabilityPanel polls={polls} />
        </div>
        <div className="dash-side">
          {alerts.data && <ActionPanel alerts={alerts.data} topology={topo.data} canAck={!!me?.can_ack} onAcked={reload} />}
          <ForecastPanel polls={polls} />
        </div>
      </div>
    </div>
  );
}

function MapPanel({ topology, error, onRetry }: { topology?: Topology; error: ApiError | null; onRetry: () => void }) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [mode, setMode] = useState<MapMode>("status");
  const modes = topology ? mapModes(topology) : [];
  const current = modes.includes(mode) ? mode : "status";
  const open = (s: MapSelection | null) => {
    const id = s?.kind === "node" && topology?.nodes.find((n) => n.id === s.id)?.device_id;
    if (id) navigate(`/devices/${id}`);
  };
  return (
    <Panel
      title={t("map.title")}
      sub={t("dash.mapSub")}
      flush
      actions={
        <>
          {topology && <Segmented label={t("map.mode")} value={current} onChange={setMode} items={modes.map((id) => ({ id, label: t(`map.mode.${id}`) }))} />}
          <Link className="btn" to="/map">
            <IconArrowsMaximize />
            {t("dash.openMap")}
          </Link>
        </>
      }
    >
      <ErrorNote error={error} onRetry={onRetry} />
      {topology ? <NetworkMap compact topology={topology} mode={current} editable={false} onSelect={open} /> : !error && <Loading />}
    </Panel>
  );
}

/**
 * The month's worst availabilities: per customer for staff, per device for a
 * customer's own user. It has its own request, repeated when `polls` advances,
 * so live events do not refetch it and its failure stays inside the panel.
 */
function AvailabilityPanel({ polls }: { polls: number }) {
  const { t, locale } = useI18n();
  const { isStaff, tenant, scope } = useSession();
  const view = `${tenant}`;
  const report = useAsync(async () => {
    const data = isStaff
      ? await api.get<Availability>(`/availability${qs(scope)}`)
      : await api.get<TenantAvailability>(`/availability/${tenant}`);
    return { view, data };
  }, [view, polls]);
  // Never the previous customer's figures under the new one's name.
  const data = report.data?.view === view ? report.data.data : undefined;
  const rows = data ? availabilityRows(data) : [];
  const month = data ? monthName(data.month, locale) : "";
  return (
    <Panel
      title={t(isStaff ? "dash.avail.tenants" : "dash.avail.devices")}
      sub={data && t("dash.avail.sub", { month, year: data.month.slice(0, 4) })}
      actions={<Link to="/reports?tab=availability">{t("dash.avail.report")}</Link>}
      flush
    >
      <ErrorNote error={report.error} onRetry={report.reload} />
      {!data ? (
        !report.error && <Loading />
      ) : rows.length === 0 ? (
        <p className="act-none">{t("rep.noData")}</p>
      ) : (
        <table className="table avail-table">
          <thead>
            <tr>
              <th>{t(isStaff ? "common.tenant" : "rep.device")}</th>
              <th>{t("dash.avail.range", { n: rows[0].days.length, month })}</th>
              <th className="r">{t("rep.achieved")}</th>
              <th className="r">{t("dash.avail.total")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.key}>
                <td className="avail-name">
                  {r.to ? <Link to={r.to}>{r.name}</Link> : r.name}
                  <span className="sub">{t("dash.avail.target", { target: fmtTarget(r.target) })}</span>
                </td>
                <td className="avail-days">
                  <DayBars compact days={r.days} target={r.target} label={t("rep.days", { name: r.name })} />
                </td>
                <td className="r num avail-pct">
                  <Achieved value={r.achieved} target={r.target} spoken={false} />
                  {r.below !== null && <span className={r.below ? "sub avail-below" : "sub"}>{t(r.below ? "rep.belowTarget" : "dash.avail.met")}</span>}
                </td>
                <td className="r num avail-total">{r.outage === null ? "—" : fmtDuration(r.outage, t)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Panel>
  );
}

/** The soonest capacity forecasts; its own request, repeated like AvailabilityPanel's. */
function ForecastPanel({ polls }: { polls: number }) {
  const { t, locale } = useI18n();
  const { tenant, scope } = useSession();
  const view = `${tenant}`;
  const list = useAsync(async () => ({ view, data: await api.get<Forecasts>(`/forecasts${qs({ ...scope, limit: FORECASTS_SHOWN })}`) }), [view, polls]);
  // Never the previous customer's forecasts under the new one's name.
  const data = list.data?.view === view ? list.data.data : undefined;
  const state = data && forecastState(data, new Date(), t, locale);
  return (
    <Panel title={t("fc.panel")} sub={state?.note ? `${t("fc.sub")} · ${state.note}` : t("fc.sub")} actions={<Link to="/reports?tab=capacity">{t("fc.report")}</Link>} flush>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {state?.warning && <p className="fc-stale fc-panel-stale">{state.warning}</p>}
      {state?.empty && <p className="act-none">{state.empty}</p>}
      {!data ? (
        !list.error && <Loading />
      ) : data.items.length === 0 ? null : (
        <ul className="fc-list">
          {data.items.map((f) => (
            <li key={f.id} className="fc-row">
              <ForecastSpark points={f.points} slope={f.slope_per_day} intercept={f.intercept} threshold={f.threshold} />
              <div>
                <p className="fc-title">
                  <Link to={`/devices/${f.device_id}`}>{forecastTitle(f, t)}</Link>
                </p>
                <p className="fc-detail">
                  {f.kind !== "memory" && `${f.hostname}, `}
                  <span className="fc-rate-text">{forecastRate(f, t)}</span>
                </p>
              </div>
              <ForecastHeadline forecast={f} timezone={data.timezone} />
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

function ActionPanel({ alerts, topology, canAck, onAcked }: { alerts: Alert[]; topology?: Topology; canAck: boolean; onAcked: () => void }) {
  const { t } = useI18n();
  const rows = needsAction(alerts, t);
  const ack = useAck(onAcked);
  // The alert does not carry the location; the map's site key does
  // ("tenantId|location"). Its site label would repeat the customer name.
  const location = (deviceId: number | null) => topology?.nodes.find((n) => n.device_id === deviceId)?.site.split("|").slice(1).join("|");
  return (
    <Panel
      title={
        <>
          {t("dash.problems")} <span className="badge">{rows.length}</span>
        </>
      }
      actions={<Link to="/alerts">{t("dash.allAlerts")}</Link>}
      flush
    >
      {rows.length === 0 ? (
        <p className="act-none">{t("al.empty")}</p>
      ) : (
        <ul className="act-list">
          {rows.slice(0, SHOWN).map((r) => (
            <AlertRow key={r.key} row={r} location={location(r.alert.device_id)} canAck={canAck} onAck={ack} />
          ))}
        </ul>
      )}
      {rows.length > SHOWN && (
        <p className="act-none">
          <Link to="/alerts">{t("dash.moreAlerts", { n: rows.length - SHOWN })}</Link>
        </p>
      )}
    </Panel>
  );
}
