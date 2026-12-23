// Ringkasan: the status strip, the network map and the alerts to act on.
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, qs, type Alert, type ApiError, type Availability, type Dashboard as Dash, type TenantAvailability, type Topology } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { AlertRow, useAck } from "../components/AlertRow";
import { Achieved, DayLegend } from "../components/Availability";
import { DayBars } from "../components/DayBars";
import { fmtClock } from "../format";
import { IconAlertTriangle, IconArrowsMaximize, IconDeviceTv, IconFileReport } from "../components/icons";
import { mapModes, type MapMode } from "../components/map/mapModel";
import { NetworkMap, type MapSelection } from "../components/map/NetworkMap";
import { Empty, ErrorNote, Loading, PageHead, Panel, Segmented, StatusStrip } from "../components/ui";
import { needsAction, stripItems, worstDevices, worstTenants } from "./dashboardData";
import { monthName } from "./reportData";

/** Alerts shown in "Perlu tindakan"; the rest are behind "Semua alert". */
const SHOWN = 8;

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
  useInterval(reload, 60_000);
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
    label: t(i.label, i.labelVars),
    note: i.note && t(i.note.key, i.note.vars),
    icon: i.key === "alerts" ? <IconAlertTriangle /> : undefined,
  }));

  return (
    <div className="dash">
      {head(summary)}
      <ErrorNote error={dash.error ?? alerts.error} onRetry={reload} />
      <StatusStrip items={strip} />
      <div className="dash-cols">
        <div className="dash-main">
          <MapPanel topology={topo.data} error={topo.error} onRetry={topo.reload} />
          <AvailabilityPanel />
        </div>
        {alerts.data && <ActionPanel alerts={alerts.data} topology={topo.data} canAck={!!me?.can_ack} onAcked={reload} />}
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
 * customer's own user. It has its own request, so live events do not refetch it
 * and its failure stays inside the panel.
 */
function AvailabilityPanel() {
  const { t, locale } = useI18n();
  const { isStaff, tenant, scope } = useSession();
  const view = `${tenant}`;
  const report = useAsync(async () => {
    const data = isStaff
      ? await api.get<Availability>(`/availability${qs(scope)}`)
      : await api.get<TenantAvailability>(`/availability/${tenant}`);
    return { view, data };
  }, [view]);
  // Never the previous customer's figures under the new one's name.
  const data = report.data?.view === view ? report.data.data : undefined;
  const rows = !data
    ? []
    : "devices" in data
      ? worstDevices(data.devices).map((d) => ({
          key: d.device_id ?? `deleted-${d.hostname}`,
          name: d.hostname,
          to: d.device_id === null ? null : `/devices/${d.device_id}`,
          days: d.days,
          achieved: d.achieved,
          target: data.tenant.target,
        }))
      : worstTenants(data.tenants).map((x) => ({
          key: x.tenant_id,
          name: x.name,
          to: `/reports?tab=availability&tenant=${x.tenant_id}`,
          days: x.days,
          achieved: x.achieved,
          target: x.target,
        }));
  return (
    <Panel
      title={t(isStaff ? "dash.avail.tenants" : "dash.avail.devices")}
      sub={data && t("dash.avail.sub", { month: monthName(data.month, locale) })}
      actions={
        <Link className="btn" to="/reports?tab=availability">
          <IconFileReport />
          {t("dash.avail.report")}
        </Link>
      }
      flush
    >
      <ErrorNote error={report.error} onRetry={report.reload} />
      {!data ? (
        !report.error && <Loading />
      ) : rows.length === 0 ? (
        <p className="act-none">{t("rep.noData")}</p>
      ) : (
        <>
          <ul className="avail-list">
            {rows.map((r) => (
              <li key={r.key}>
                <span className="avail-name">
                  {r.to ? <Link to={r.to}>{r.name}</Link> : r.name}
                </span>
                <DayBars compact days={r.days} label={t("rep.days", { name: r.name })} />
                <span className="avail-pct">
                  <Achieved value={r.achieved} target={r.target} />
                </span>
              </li>
            ))}
          </ul>
          <DayLegend />
        </>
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
