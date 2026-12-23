// Ringkasan: the status strip, the network map and the alerts to act on.
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, qs, type Alert, type ApiError, type Dashboard as Dash, type Topology } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtClock, fmtDuration, since } from "../format";
import { IconAlertTriangle, IconArrowsMaximize, IconDeviceTv, IconTopologyStar3, IconUser } from "../components/icons";
import { mapModes, type MapMode } from "../components/map/mapModel";
import { NetworkMap, type MapSelection } from "../components/map/NetworkMap";
import { Empty, ErrorNote, Led, Loading, PageHead, Panel, Segmented, SevBadge, StatusStrip, errText, useToast } from "../components/ui";
import { needsAction, stripItems, type ActionRow } from "./dashboardData";

/** Alerts shown in "Perlu tindakan"; the rest are behind "Semua alert". */
const SHOWN = 8;
const SEVERITY_LED = { critical: "down", warning: "warning", info: "unknown" } as const;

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
  const strip = stripItems(d, alerts.data ?? []).map((i) => ({
    ...i,
    label: t(i.label),
    note: i.note && t(i.note.key, i.note.vars),
    icon: i.key === "alerts" ? <IconAlertTriangle /> : undefined,
  }));

  return (
    <div className="dash">
      {head(summary)}
      <ErrorNote error={dash.error ?? alerts.error} onRetry={reload} />
      <StatusStrip items={strip} />
      <div className="dash-cols">
        <MapPanel topology={topo.data} error={topo.error} onRetry={topo.reload} />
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

function ActionPanel({ alerts, topology, canAck, onAcked }: { alerts: Alert[]; topology?: Topology; canAck: boolean; onAcked: () => void }) {
  const { t } = useI18n();
  const toast = useToast();
  const rows = needsAction(alerts);
  const ack = async (a: Alert) => {
    try {
      await api.post<Alert>(`/alerts/${a.id}/ack`);
      onAcked();
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };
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
            <ActionItem key={r.key} row={r} location={location(r.alert.device_id)} canAck={canAck} onAck={ack} />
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

function ActionItem({ row, location, canAck, onAck }: { row: ActionRow; location?: string; canAck: boolean; onAck: (a: Alert) => void }) {
  const { t, locale } = useI18n();
  const a = row.alert;
  const cause = row.rootCause;
  const who = a.acked_by_name || a.acked_by_email;
  return (
    <li className="act">
      <h3 className="act-title">
        <Led status={SEVERITY_LED[a.severity]} />
        <span>{row.title}</span>
        <SevBadge sev={a.severity} />
      </h3>
      <p className="act-scope">
        {location ? `${a.tenant_name}, ${location}` : a.tenant_name}. {t("dash.sinceAge", { at: fmtClock(a.started_at, locale), age: fmtDuration(since(a.started_at), t) })}
      </p>
      {cause && (
        <div className="act-cause">
          <IconTopologyStar3 />
          <div>
            <p>{t("dash.rootCause", { n: cause.held.length + cause.hidden })}</p>
            {cause.held.length > 0 && (
              <details>
                <summary>{t("dash.heldList")}</summary>
                <ul>
                  {a.held_devices.map((d) => (
                    <li key={d.id}>
                      <Link to={`/devices/${d.id}`}>{d.hostname}</Link>
                    </li>
                  ))}
                  {cause.hidden > 0 && <li>{t("dash.heldMore", { n: cause.hidden })}</li>}
                </ul>
              </details>
            )}
          </div>
        </div>
      )}
      <div className="act-foot">
        {a.device_id != null && (
          <Link className="btn btn-small" to={`/devices/${a.device_id}`}>
            {t("dash.handle")}
          </Link>
        )}
        {canAck && a.state === "firing" && (
          <button type="button" className="btn btn-small" onClick={() => onAck(a)}>
            <IconUser />
            {t("al.ack")}
          </button>
        )}
        {a.state === "acknowledged" && (
          <span className="act-acked">
            <IconUser />
            {t("dash.ackedAt", { who: who ?? "", at: a.acked_at ? fmtClock(a.acked_at, locale) : "" })}
          </span>
        )}
      </div>
    </li>
  );
}
