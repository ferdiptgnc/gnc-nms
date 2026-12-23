import { useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { api, type Device, type DeviceClients, type DevicePoller, type Event, type PollerRowsView, type Port, type Sensor } from "../api";
import { useAsync } from "../hooks";
import { useLive } from "../live";
import { canEditTenant, useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtAgo, fmtBps, fmtDuration, fmtNum, fmtSpeed, fmtTime } from "../format";
import { Chart, RangePicker, type RangeKey } from "../components/Chart";
import { Metrics } from "../components/Metrics";
import { PollerTables } from "../components/PollerTables";
import { ClientsTab } from "../components/ClientsTab";
import { WalkPanel } from "../components/WalkPanel";
import { metricItems } from "../components/pollerData";
import { eventLed, plainTitle } from "./dashboardData";
import { DeviceForm, fromDevice } from "../components/DeviceForm";
import { systemName, vendorName } from "../components/deviceNames";
import { ConfirmDelete, Empty, ErrorNote, Led, Loading, Modal, StatusBadge, Tabs, errText, reasonText, useToast } from "../components/ui";

type Tab = "graphs" | "tables" | "ports" | "sensors" | "clients" | "events";

export function DeviceDetail() {
  const { t, locale } = useI18n();
  const { me, isStaff } = useSession();
  const toast = useToast();
  const nav = useNavigate();
  const id = Number(useParams().id);
  const [params, setParams] = useSearchParams();
  const tab = (params.get("tab") as Tab) || "graphs";
  const [range, setRange] = useState<RangeKey>("24h");
  const [metric, setMetric] = useState("");
  const [polling, setPolling] = useState(false);
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [walking, setWalking] = useState(false);

  const dev = useAsync(() => api.get<Device>(`/devices/${id}`), [id]);
  const ports = useAsync(() => api.get<Port[]>(`/devices/${id}/ports`), [id]);
  const sensors = useAsync(() => api.get<Sensor[]>(`/devices/${id}/sensors`), [id]);
  const events = useAsync(() => api.get<Event[]>(`/devices/${id}/events?limit=100`), [id]);
  const pollers = useAsync(() => api.get<DevicePoller[]>(`/devices/${id}/pollers`), [id]);
  const tables = useAsync(() => api.get<PollerRowsView[]>(`/devices/${id}/poller-rows`), [id]);
  const clients = useAsync(() => api.get<DeviceClients>(`/devices/${id}/clients`), [id]);
  useLive(["device"], (e) => {
    if (e.data.id === id || e.data.device_id === id) {
      dev.reload();
      events.reload();
      tables.reload();
      clients.reload();
    }
  });

  if (dev.error) return <ErrorNote error={dev.error} onRetry={dev.reload} />;
  if (!dev.data) return <Loading />;
  const d = dev.data;
  const canEdit = canEditTenant(me, d.tenant_id);
  const canPoll = me?.can_ack && (me.user.role !== "tenant_admin" || me.user.tenant_id === d.tenant_id);

  const setTab = (x: Tab) => {
    const next = new URLSearchParams(params);
    next.set("tab", x);
    if (x !== "ports") next.delete("port");
    setParams(next, { replace: true });
  };

  const pollNow = async () => {
    setPolling(true);
    try {
      dev.setData(await api.post<Device>(`/devices/${id}/poll`));
      ports.reload();
      sensors.reload();
      events.reload();
      toast(t("det.polled"));
    } catch (e) {
      toast(errText(e, t), "err");
    } finally {
      setPolling(false);
    }
  };

  const facts: [Key, string, string?][] = [
    ["det.vendor", vendorName(d.vendor)],
    ["det.model", d.model],
    ["det.os", systemName(d.os, d.version)],
    ["det.serial", d.serial, "mono"],
    ["det.uptime", d.uptime_s ? fmtDuration(d.uptime_s, t) : "", "num"],
    ["det.rtt", d.icmp_rtt_ms ? `${fmtNum(d.icmp_rtt_ms)} ms` : "", "num"],
    ["det.loss", d.last_polled_at ? `${fmtNum(d.icmp_loss * 100, 0)}%` : ""],
    ["det.lastPoll", d.last_polled_at ? `${fmtTime(d.last_polled_at, locale)} (${fmtAgo(d.last_polled_at, t)})` : t("common.never")],
    ["det.pollTime", d.last_poll_ms ? `${d.last_poll_ms} ms` : ""],
    ["det.location", d.location],
    ["det.tags", (d.tags ?? []).join(", ")],
  ];
  const reported = new Set((sensors.data ?? []).map((s) => s.kind));
  // Ping and poll duration exist for every device; the rest only when the device reports them.
  const kinds = ["cpu", "memory", "rtt", "loss", "temperature", "voltage", "sessions", "poll"].filter((k) => ["rtt", "loss", "poll"].includes(k) || reported.has(k));
  const items = metricItems(kinds, pollers.data ?? [], t);
  const why = reasonText(d.status_reason, t);

  return (
    <div>
      <Link to="/devices" className="back">
        {t("det.back")}
      </Link>
      <header className="dev-head">
        <div>
          <h1>{d.hostname}</h1>
          <p className="dev-sub">
            <StatusBadge status={d.status} reason={d.status_reason} />
            <span className="mono">{d.ip}</span>
            {isStaff && <span>{d.tenant_name}</span>}
            {d.sys_name && d.sys_name !== d.hostname && (
              <span>
                sysName <span className="mono">{d.sys_name}</span>
              </span>
            )}
          </p>
          {why && <p className="dev-reason">{why}</p>}
        </div>
        <div className="page-actions">
          {isStaff && (
            <button type="button" className="btn" onClick={() => setWalking(true)} aria-expanded={walking}>
              {t("wk.title")}
            </button>
          )}
          {canPoll && (
            <button type="button" className="btn btn-primary" onClick={pollNow} disabled={polling}>
              {polling ? t("det.polling") : t("det.pollNow")}
            </button>
          )}
          {canEdit && (
            <>
              <button type="button" className="btn" onClick={() => setEditing(true)}>
                {t("det.edit")}
              </button>
              <button type="button" className="btn btn-quiet danger" onClick={() => setDeleting(true)}>
                {t("det.delete")}
              </button>
            </>
          )}
        </div>
      </header>

      <dl className="facts">
        {facts.map(([k, v, cls]) => (
          <div key={k}>
            <dt>{t(k)}</dt>
            <dd className={v ? cls : "muted"}>{v || "—"}</dd>
          </div>
        ))}
      </dl>

      {walking && <WalkPanel deviceId={id} onClose={() => setWalking(false)} />}

      <Tabs<Tab>
        value={tab}
        onChange={setTab}
        items={[
          { id: "graphs", label: t("det.tab.graphs") },
          ...(tables.data?.length ? [{ id: "tables" as const, label: t("det.tab.tables"), count: tables.data.length }] : []),
          { id: "ports", label: t("det.tab.ports"), count: ports.data?.length },
          { id: "sensors", label: t("det.tab.sensors"), count: sensors.data?.length },
          ...(clients.data?.clients.length || clients.data?.sources.length
            ? [{ id: "clients" as const, label: t("det.tab.clients"), count: clients.data.clients.filter((c) => c.connected).length }]
            : []),
          { id: "events", label: t("det.tab.events") },
        ]}
      />

      {tab === "graphs" && (
        <section>
          <div className="chart-bar">
            <RangePicker value={range} onChange={setRange} />
            <span className="muted small">{t("chart.hint")}</span>
          </div>
          {sensors.data ? <Metrics deviceId={id} items={items} range={range} picked={metric} onPick={setMetric} /> : <Loading />}
        </section>
      )}

      {tab === "tables" &&
        (tables.data ? <PollerTables views={tables.data} staff={isStaff} /> : tables.error ? <ErrorNote error={tables.error} onRetry={tables.reload} /> : <Loading />)}

      {tab === "ports" && <PortsTab deviceId={id} ports={ports.data} error={ports.error} range={range} setRange={setRange} />}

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

      {tab === "events" &&
        (!events.data ? (
          <Loading />
        ) : events.data.length === 0 ? (
          <Empty>{t("det.noEvents")}</Empty>
        ) : (
          <ol className="log">
            {events.data.map((e) => (
              <li key={e.id}>
                <time dateTime={e.created_at} title={fmtTime(e.created_at, locale)}>
                  {fmtTime(e.created_at, locale, false)}
                </time>
                <p className="log-msg">
                  <Led status={eventLed(e.kind)} />
                  <span>{plainTitle(e.message)}</span>
                </p>
              </li>
            ))}
          </ol>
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

function PortsTab({ deviceId, ports, error, range, setRange }: { deviceId: number; ports?: Port[]; error: unknown; range: RangeKey; setRange: (r: RangeKey) => void }) {
  const { t } = useI18n();
  const [params, setParams] = useSearchParams();
  const sel = Number(params.get("port") || 0);
  if (error) return <ErrorNote error={error} />;
  if (!ports) return <Loading />;
  if (ports.length === 0) return <Empty>{t("det.noPorts")}</Empty>;
  const picked = ports.find((p) => p.if_index === sel);
  const pick = (ifIndex: number) => {
    const next = new URLSearchParams(params);
    next.set("port", String(ifIndex));
    setParams(next, { replace: true });
  };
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
                <tr key={p.id} className={p.if_index === sel ? "row-on" : undefined}>
                  <td>
                    <button type="button" className="linkish mono" onClick={() => pick(p.if_index)} aria-pressed={p.if_index === sel}>
                      {p.name || p.descr}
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
              <h3>{t("det.portTraffic", { port: picked.name || picked.descr })}</h3>
              <RangePicker value={range} onChange={setRange} />
            </div>
            <Chart deviceId={deviceId} kind="traffic" ifIndex={picked.if_index} range={range} height={240} />
            <Chart deviceId={deviceId} kind="errors" ifIndex={picked.if_index} range={range} height={140} title={t("chart.errors")} />
          </>
        ) : (
          <p className="muted">{t("det.pickPort")}</p>
        )}
      </div>
    </section>
  );
}
