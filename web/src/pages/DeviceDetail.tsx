// One device (spec 8): who and how it is, its sensors, and tabs for its port
// faceplate, ports, graphs, sensors, poller tables, clients and events.
import { useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";
import {
  api, type Alert, type Device, type DeviceClients, type DevicePoller, type Event, type Neighbor, type PollerRowsView, type Port, type Sensor, type Thresholds,
} from "../api";
import { useAsync } from "../hooks";
import { useLive } from "../live";
import { canEditTenant, useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtAgo, fmtBps, fmtClock, fmtDuration, fmtNum, fmtSpeed, fmtTime } from "../format";
import { Chart, RangePicker, type RangeKey } from "../components/Chart";
import { LiveToggle, LiveTraffic } from "../components/LiveTraffic";
import { marks, type Marks } from "../components/chartMarks";
import { Metrics } from "../components/Metrics";
import { PollerTables } from "../components/PollerTables";
import { ClientsTab } from "../components/ClientsTab";
import { NeighborsPanel, NeighborsTab } from "../components/NeighborsTab";
import { WalkPanel } from "../components/WalkPanel";
import { PortFaceplate } from "../components/PortFaceplate";
import { isPhysical, portName, utilPercent } from "../components/portLayout";
import { SensorStrip } from "../components/SensorStrip";
import { sensorTiles, type TileId } from "../components/sensorStrip";
import { reasonText, statusSeconds } from "../components/deviceStatus";
import { metricItems } from "../components/pollerData";
import { eventLed, eventText, groupEvents, type EventGroup } from "./dashboardData";
import { DeviceForm, fromDevice } from "../components/DeviceForm";
import { systemName, vendorName } from "../components/deviceNames";
import { IconDotsVertical, IconLayoutDashboard, IconListSearch, IconPencil, IconRefresh, IconShieldLock, IconTrash } from "../components/icons";
import {
  Breadcrumb, ConfirmDelete, Empty, ErrorNote, Led, Loading, Menu, Modal, Panel, Tabs, errText, useToast, type MenuItem,
} from "../components/ui";

type Tab = "summary" | "ports" | "graphs" | "sensors" | "tables" | "clients" | "neighbors" | "events";
/** The marks of a chart of one kind, on a device or on one of its ports. */
type Mark = (kind: string, port?: Port) => (from: number, to: number) => Marks;

export function DeviceDetail() {
  const { t } = useI18n();
  const { me, isStaff } = useSession();
  const toast = useToast();
  const nav = useNavigate();
  const id = Number(useParams().id);
  const [params, setParams] = useSearchParams();
  const tab = (params.get("tab") as Tab) || "summary";
  const [range, setRange] = useState<RangeKey>("24h");
  const [polling, setPolling] = useState(false);
  // The port whose overview card shows live traffic; picking another port ends it.
  const [liveIf, setLiveIf] = useState<number | null>(null);
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [walking, setWalking] = useState(false);
  // The busiest port when the page opened: it must not change with every poll.
  const opened = useRef({ device: 0, ifIndex: 0 });

  const dev = useAsync(() => api.get<Device>(`/devices/${id}`), [id]);
  const ports = useAsync(() => api.get<Port[]>(`/devices/${id}/ports`), [id]);
  const sensors = useAsync(() => api.get<Sensor[]>(`/devices/${id}/sensors`), [id]);
  const events = useAsync(() => api.get<Event[]>(`/devices/${id}/events?limit=500`), [id]);
  const alerts = useAsync(() => api.get<Alert[]>(`/alerts?device=${id}&state=all&limit=200`), [id]);
  const thresholds = useAsync(() => api.get<Thresholds>(`/devices/${id}/thresholds`), [id]);
  const pollers = useAsync(() => api.get<DevicePoller[]>(`/devices/${id}/pollers`), [id]);
  const tables = useAsync(() => api.get<PollerRowsView[]>(`/devices/${id}/poller-rows`), [id]);
  const clients = useAsync(() => api.get<DeviceClients>(`/devices/${id}/clients`), [id]);
  const neighbors = useAsync(() => api.get<Neighbor[]>(`/devices/${id}/neighbors`), [id]);
  // Two subscriptions, as each keeps only the newest event of its debounce:
  // together an alert would swallow this device's own update. Other devices'
  // events are refused before the debounce for the same reason.
  useLive(
    ["device"],
    () => {
      dev.reload();
      ports.reload();
      sensors.reload();
      events.reload();
      tables.reload();
      clients.reload();
      neighbors.reload();
    },
    800,
    (e) => e.data.id === id || e.data.device_id === id,
  );
  // A fired or resolved alert does not say which device it is about.
  useLive(["alert"], () => {
    alerts.reload();
    events.reload();
  });

  if (dev.error) return <ErrorNote error={dev.error} onRetry={dev.reload} />;
  if (!dev.data) return <Loading />;
  const d = dev.data;
  const canEdit = canEditTenant(me, d.tenant_id);
  const canPoll = me?.can_ack && (me.user.role !== "tenant_admin" || me.user.tenant_id === d.tenant_id);

  const go = (values: Record<string, string>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(values)) next.set(k, v);
    setParams(next, { replace: true });
  };
  const pickPort = (ifIndex: number) => go({ port: String(ifIndex) });
  const openTile = (tile: TileId) => go(tile === "ports" ? { tab: "ports" } : { tab: "graphs", metric: tile });

  const pollNow = async () => {
    setPolling(true);
    try {
      dev.setData(await api.post<Device>(`/devices/${id}/poll`));
      ports.reload();
      sensors.reload();
      events.reload();
      neighbors.reload();
      toast(t("det.polled"));
    } catch (e) {
      toast(errText(e, t), "err");
    } finally {
      setPolling(false);
    }
  };
  const resetPin = async () => {
    try {
      await api.post<Device>(`/devices/${id}/api-pin/reset`);
      toast(t("add.pinResetDone"));
      dev.reload();
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };

  const mark: Mark = (kind, port) => (from, to) =>
    marks(events.data ?? [], alerts.data ?? [], thresholds.data ?? {}, {
      kind, from, to, ifIndex: port?.if_index, portId: port?.id, speedBps: port?.speed_bps, thresholdText: t("chart.threshold"),
    });

  const reported = new Set((sensors.data ?? []).map((s) => s.kind));
  // Ping and poll duration exist for every device; the rest only when the device reports them.
  const kinds = ["cpu", "memory", "rtt", "loss", "temperature", "voltage", "sessions", "poll"].filter((k) => ["rtt", "loss", "poll"].includes(k) || reported.has(k));
  const items = metricItems(kinds, pollers.data ?? [], t);
  const tiles =
    sensors.data && ports.data
      ? sensorTiles(sensors.data, ports.data, d, { of: (up, total) => t("tile.of", { up, total }), adminDown: (n) => t("tile.adminDown", { n }) })
      : [];
  const why = reasonText(d, t);
  const held = statusSeconds(d, events.data ?? []);
  const model = [vendorName(d.vendor), d.model].filter(Boolean).join(" ");
  const system = [model, systemName(d.os, d.version)].filter(Boolean).join(", ");
  // The port whose traffic the overview shows: the picked one, else the busiest.
  const busiest = (ports.data ?? []).filter(isPhysical).sort((a, b) => utilPercent(b) - utilPercent(a))[0];
  if (busiest && busiest.device_id === id && opened.current.device !== id) opened.current = { device: id, ifIndex: busiest.if_index };
  const byIndex = (ifIndex: number) => ports.data?.find((p) => p.if_index === ifIndex);
  const picked = byIndex(Number(params.get("port"))) ?? byIndex(opened.current.ifIndex) ?? busiest;

  const actions: MenuItem[] = [
    ...(d.api_cert_sha256 ? [{ label: t("det.resetPin"), icon: <IconShieldLock />, onSelect: resetPin }] : []),
    { label: t("det.delete"), icon: <IconTrash />, danger: true, onSelect: () => setDeleting(true) },
  ];

  return (
    <div>
      <Breadcrumb
        items={[
          { label: t("nav.devices"), to: "/devices" },
          ...(d.location ? [{ label: d.location, to: `/devices?q=${encodeURIComponent(d.location)}` }] : []),
          { label: d.hostname },
        ]}
      />
      <header className="dd-head">
        <div>
          <h1>{d.hostname}</h1>
          <p className="dd-meta">
            <span className={`dd-status st-${d.status}`}>
              <Led status={d.status} />
              {t(`status.${d.status}`)}
              {held !== null && ` ${fmtDuration(held, t)}`}
            </span>
            <span className="mono">{d.ip}</span>
            <span>{d.tenant_name}</span>
            {system && <span>{system}</span>}
          </p>
          {why && <p className="dd-reason">{why}</p>}
        </div>
        <div className="page-actions">
          {isStaff && (
            <button type="button" className="btn" onClick={() => setWalking(true)} aria-expanded={walking}>
              <IconListSearch />
              {t("wk.title")}
            </button>
          )}
          {canPoll && (
            <button type="button" className="btn" onClick={pollNow} disabled={polling}>
              <IconRefresh />
              {polling ? t("det.polling") : t("det.pollNow")}
            </button>
          )}
          {canEdit && (
            <>
              <button type="button" className="btn btn-primary" onClick={() => setEditing(true)}>
                <IconPencil />
                {t("det.edit")}
              </button>
              <Menu className="btn btn-icon" label={t("det.more")} trigger={<IconDotsVertical />} items={actions} />
            </>
          )}
        </div>
      </header>

      {walking && <WalkPanel deviceId={id} onClose={() => setWalking(false)} />}

      <SensorStrip deviceId={id} tiles={tiles} onPick={openTile} />

      <div className="dd-tabs">
        <Tabs<Tab>
          value={tab}
          onChange={(x) => go({ tab: x })}
          items={[
            { id: "summary", label: t("det.tab.summary"), icon: <IconLayoutDashboard /> },
            { id: "ports", label: t("det.tab.ports"), count: ports.data?.length },
            { id: "graphs", label: t("det.tab.graphs") },
            { id: "sensors", label: t("det.tab.sensors"), count: sensors.data?.length },
            ...(tables.data?.length ? [{ id: "tables" as const, label: t("det.tab.tables"), count: tables.data.length }] : []),
            ...(clients.data?.clients.length || clients.data?.sources.length
              ? [{ id: "clients" as const, label: t("det.tab.clients"), count: clients.data.clients.filter((c) => c.connected).length }]
              : []),
            { id: "neighbors", label: t("det.tab.neighbors"), count: neighbors.data?.filter((n) => !n.missing).length },
            { id: "events", label: t("det.tab.events") },
          ]}
        />
      </div>
      {/* Without these the charts would silently lack their bands and threshold. */}
      <ErrorNote error={alerts.error} onRetry={alerts.reload} />
      <ErrorNote error={thresholds.error} onRetry={thresholds.reload} />

      {tab === "summary" && (
        <div className="dd-cols">
          <div>
            <Panel
              title={t("det.portPanel")}
              sub={t("det.portPanelSub")}
              actions={
                <button type="button" className="linkish" onClick={() => go({ tab: "ports" })}>
                  {t("det.portTable")}
                </button>
              }
            >
              {ports.error ? (
                <ErrorNote error={ports.error} onRetry={ports.reload} />
              ) : !ports.data ? (
                <Loading />
              ) : ports.data.length === 0 ? (
                <p className="muted">{t("det.noPorts")}</p>
              ) : (
                <PortFaceplate deviceId={id} title={model} ports={ports.data} neighbors={neighbors.data} selected={picked?.if_index} onPick={pickPort} />
              )}
            </Panel>
            {picked && (
              <Panel
                title={
                  <>
                    {t("chart.traffic")} <span className="mono">{portName(picked)}</span>
                  </>
                }
                sub={liveIf === picked.if_index ? t("live.window") : t("range.24h")}
                actions={<LiveToggle on={liveIf === picked.if_index} onChange={(on) => setLiveIf(on ? picked.if_index : null)} />}
              >
                {liveIf === picked.if_index ? (
                  <LiveTraffic key={picked.if_index} deviceId={id} port={picked} height={260} />
                ) : (
                  <Chart key={picked.if_index} deviceId={id} kind="traffic" ifIndex={picked.if_index} range="24h" height={260} mark={mark("traffic", picked)} />
                )}
              </Panel>
            )}
          </div>
          <div>
            <Panel
              flush
              title={t("det.recent")}
              actions={
                <button type="button" className="linkish" onClick={() => go({ tab: "events" })}>
                  {t("det.allEvents")}
                </button>
              }
            >
              {!events.data ? (
                <p className="dd-none">{events.error ? errText(events.error, t) : t("common.loading")}</p>
              ) : events.data.length === 0 ? (
                <p className="dd-none">{t("det.noEvents")}</p>
              ) : (
                <EventList groups={groupEvents(events.data).slice(0, 5)} />
              )}
            </Panel>
            <NeighborsPanel rows={neighbors.data ?? []} onAll={() => go({ tab: "neighbors" })} />
            <Panel title={t("det.info")}>
              <Info device={d} />
            </Panel>
          </div>
        </div>
      )}

      {tab === "graphs" && (
        <section>
          <div className="chart-bar">
            <RangePicker value={range} onChange={setRange} />
            <span className="muted small">{t("chart.hint")}</span>
          </div>
          {sensors.data ? (
            <Metrics deviceId={id} items={items} range={range} picked={params.get("metric") ?? ""} onPick={(metric) => go({ metric })} mark={mark} />
          ) : (
            <Loading />
          )}
        </section>
      )}

      {tab === "tables" &&
        (tables.data ? <PollerTables views={tables.data} staff={isStaff} /> : tables.error ? <ErrorNote error={tables.error} onRetry={tables.reload} /> : <Loading />)}

      {tab === "ports" && (
        <PortsTab deviceId={id} ports={ports.data} error={ports.error} selected={Number(params.get("port"))} onPick={pickPort} range={range} setRange={setRange} mark={mark} />
      )}

      {tab === "sensors" &&
        (!sensors.data ? (
          <Loading />
        ) : sensors.data.length === 0 ? (
          <Empty>{t("det.noSensors")}</Empty>
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>{t("col.sensor")}</th>
                  <th>{t("ch.kind")}</th>
                  <th className="r">{t("col.value")}</th>
                  <th>{t("det.lastPoll")}</th>
                </tr>
              </thead>
              <tbody>
                {sensors.data.map((s) => (
                  <tr key={s.id}>
                    <td>{s.descr || s.idx}</td>
                    <td>{t(`chart.${s.kind}` as Key)}</td>
                    <td className="r num">
                      {fmtNum(s.value)} {s.unit}
                    </td>
                    <td>{fmtAgo(s.updated_at, t)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}

      {tab === "clients" &&
        (clients.data ? <ClientsTab data={clients.data} /> : clients.error ? <ErrorNote error={clients.error} onRetry={clients.reload} /> : <Loading />)}

      {tab === "neighbors" &&
        (neighbors.data ? <NeighborsTab rows={neighbors.data} /> : neighbors.error ? <ErrorNote error={neighbors.error} onRetry={neighbors.reload} /> : <Loading />)}

      {tab === "events" &&
        (!events.data ? (
          <Loading />
        ) : events.data.length === 0 ? (
          <Empty>{t("det.noEvents")}</Empty>
        ) : (
          <Panel flush title={t("det.tab.events")}>
            <EventList groups={groupEvents(events.data)} />
          </Panel>
        ))}

      {editing && (
        <Modal title={t("det.edit")} onClose={() => setEditing(false)} wide>
          <DeviceForm
            initial={fromDevice(d)}
            editing={d.id}
            parentHidden={d.parent_outside_scope}
            pin={d.api_cert_sha256}
            onPinReset={dev.reload}
            submitLabel={t("common.save")}
            onCancel={() => setEditing(false)}
            onSubmit={async (v) => {
              dev.setData(await api.patch<Device>(`/devices/${d.id}`, v));
              setEditing(false);
              toast(t("common.saved"));
            }}
          />
        </Modal>
      )}
      {deleting && (
        <ConfirmDelete
          name={d.hostname}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await api.del(`/devices/${d.id}`);
            toast(t("common.deleted"));
            nav("/devices");
          }}
        />
      )}
    </div>
  );
}

function EventList({ groups }: { groups: EventGroup[] }) {
  const { t, locale } = useI18n();
  return (
    <ol className="ev-list">
      {groups.map((g) => (
        <li key={g.key}>
          <time dateTime={g.at} title={fmtTime(g.at, locale)}>
            {fmtClock(g.at, locale)}
          </time>
          <Led status={eventLed(g.kind)} />
          <span>{eventText(g, t)}</span>
        </li>
      ))}
    </ol>
  );
}

/** The facts of a device that the title row has no room for. */
function Info({ device: d }: { device: Device }) {
  const { t, locale } = useI18n();
  const facts: [Key, string, string?][] = [
    ["det.location", d.location],
    ["det.sysName", d.sys_name, "mono"],
    ["det.serial", d.serial],
    ["det.uptime", d.uptime_s ? fmtDuration(d.uptime_s, t) : ""],
    ["det.lastPoll", d.last_polled_at ? `${fmtTime(d.last_polled_at, locale)} (${fmtAgo(d.last_polled_at, t)})` : t("common.never")],
    ["det.pollTime", d.last_poll_ms ? `${d.last_poll_ms} ms` : ""],
    ["det.tags", (d.tags ?? []).join(", ")],
  ];
  return (
    <dl className="dd-info">
      {facts.map(([k, v, cls]) => (
        <div key={k} className="dd-fact">
          <dt>{t(k)}</dt>
          <dd className={v ? cls : "muted"}>{v || "—"}</dd>
        </div>
      ))}
    </dl>
  );
}

function PortsTab({ deviceId, ports, error, selected, onPick, range, setRange, mark }: {
  deviceId: number; ports?: Port[]; error: unknown; selected: number; onPick: (ifIndex: number) => void; range: RangeKey; setRange: (r: RangeKey) => void; mark: Mark;
}) {
  const { t } = useI18n();
  const [liveIf, setLiveIf] = useState<number | null>(null);
  if (error) return <ErrorNote error={error} />;
  if (!ports) return <Loading />;
  if (ports.length === 0) return <Empty>{t("det.noPorts")}</Empty>;
  const picked = ports.find((p) => p.if_index === selected);
  const live = picked !== undefined && liveIf === picked.if_index;
  return (
    <section className="ports">
      <div className="table-wrap">
        <table className="table">
          <thead>
            <tr>
              <th>{t("col.port")}</th>
              <th>{t("col.alias")}</th>
              <th>{t("col.status")}</th>
              <th className="r">{t("col.speed")}</th>
              <th className="r">{t("col.in")}</th>
              <th className="r">{t("col.out")}</th>
              <th className="r">{t("col.util")}</th>
            </tr>
          </thead>
          <tbody>
            {ports.map((p) => {
              const util = p.speed_bps > 0 ? Math.round((Math.max(p.in_bps, p.out_bps) / p.speed_bps) * 1000) / 10 : 0;
              const st = p.admin_status === 2 ? "adminDown" : p.oper_status === 1 ? "up" : "down";
              return (
                <tr key={p.id} className={p.if_index === selected ? "row-on" : undefined}>
                  <td>
                    <button type="button" className="linkish mono" onClick={() => onPick(p.if_index)} aria-pressed={p.if_index === selected}>
                      {portName(p)}
                    </button>
                  </td>
                  <td>{p.alias || "—"}</td>
                  <td>
                    <span className={`status st-${st === "adminDown" ? "unknown" : st}`}>
                      <Led status={st === "adminDown" ? "unknown" : st} />
                      {t(`port.${st}` as Key)}
                    </span>
                  </td>
                  <td className="r num">{fmtSpeed(p.speed_bps)}</td>
                  <td className="r num">{fmtBps(p.in_bps)}</td>
                  <td className="r num">{fmtBps(p.out_bps)}</td>
                  <td className="r">
                    <span className={util >= 80 ? "util hot" : "util"} title={`${fmtNum(util)}%`}>
                      <span className="util-bar" style={{ width: `${Math.min(100, util)}%` }} />
                      <span className="num">{fmtNum(util, util < 10 ? 1 : 0)}%</span>
                    </span>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <div className="port-chart">
        {picked ? (
          <>
            <div className="chart-bar">
              <div className="chart-head">
                <h3>
                  {t("chart.traffic")} <span className="mono">{portName(picked)}</span>
                </h3>
                <LiveToggle on={live} onChange={(on) => setLiveIf(on ? picked.if_index : null)} />
              </div>
              {live ? <span className="muted small">{t("live.window")}</span> : <RangePicker value={range} onChange={setRange} />}
            </div>
            {live ? (
              <LiveTraffic key={picked.if_index} deviceId={deviceId} port={picked} height={240} />
            ) : (
              <Chart deviceId={deviceId} kind="traffic" ifIndex={picked.if_index} range={range} height={240} mark={mark("traffic", picked)} />
            )}
            <Chart deviceId={deviceId} kind="errors" ifIndex={picked.if_index} range={range} height={140} title={t("chart.errors")} mark={mark("errors", picked)} />
          </>
        ) : (
          <p className="muted">{t("det.pickPort")}</p>
        )}
      </div>
    </section>
  );
}
