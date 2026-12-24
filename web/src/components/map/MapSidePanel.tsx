// What the map shows about the device or link that was clicked.
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { api, qs, type Alert, type Device, type Topology, type TopologyEdge, type TopologyNode } from "../../api";
import { fmtBps, fmtDuration, fmtSpeed } from "../../format";
import { useAsync } from "../../hooks";
import { useI18n, type Key } from "../../i18n";
import { useLive } from "../../live";
import { alertDescription } from "../../pages/dashboardData";
import { canEditTenant, useSession } from "../../session";
import { unmonitoredLink } from "../neighborsData";
import { IconX } from "../icons";
import { ErrorNote, Panel, SevBadge, StatusBadge, Tooltip } from "../ui";
import { reasonText } from "../deviceStatus";
import type { MapSelection } from "./NetworkMap";

export function MapSidePanel({ topology, selected, onClose }: { topology: Topology; selected: MapSelection; onClose: () => void }) {
  const { t } = useI18n();
  const node = (id: string) => topology.nodes.find((n) => n.id === id);
  const name = (n: TopologyNode) => (n.external ? t("map.external") : n.name || n.ip);
  const close = (
    <Tooltip label={t("common.close")}>
      <button type="button" className="btn btn-quiet map-close" aria-label={t("common.close")} onClick={onClose}>
        <IconX />
      </button>
    </Tooltip>
  );

  if (selected.kind === "node") {
    const n = node(selected.id);
    if (!n || n.external) return null;
    if (n.unmonitored) {
      return (
        <Panel title={name(n)} actions={close}>
          <UnmonitoredFacts topology={topology} node={n} />
        </Panel>
      );
    }
    // A parent outside the scope shows as a link from the external node, or as
    // the cable to it that replaced that link.
    const outside = topology.edges.some(
      (e) => (e.to === n.id && e.from === "ext:gnc") || (e.parent && e.from === n.id && e.to === "ext:gnc"),
    );
    return (
      <Panel title={name(n)} actions={close}>
        <DeviceFacts key={n.id} node={n} outside={outside} />
      </Panel>
    );
  }
  const e = topology.edges.find((x) => x.id === selected.id);
  const from = e && node(e.from);
  const to = e && node(e.to);
  if (!e || !from || !to) return null;
  return (
    <Panel title={t("map.panel.link")} actions={close}>
      <LinkFacts
        edge={e}
        ends={
          e.kind === "parent"
            ? [[t("map.panel.from"), from, e.from_port], [t("map.panel.to"), to, e.to_port]]
            : [[t("map.panel.endA"), from, e.from_port], [t("map.panel.endB"), to, e.to_port]]
        }
        name={name}
      />
    </Panel>
  );
}

function Facts({ items }: { items: [string, ReactNode][] }) {
  return (
    <dl className="map-facts">
      {items.map(([k, v]) => (
        <div key={k}>
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

function UnmonitoredFacts({ topology, node }: { topology: Topology; node: TopologyNode }) {
  const { t } = useI18n();
  const { me } = useSession();
  const link = unmonitoredLink(topology, node);
  return (
    <>
      <Facts
        items={[
          [t("map.panel.status"), t("nb.unmonitored")],
          ["IP", node.ip ? <span className="mono">{node.ip}</span> : "—"],
        ]}
      />
      {link && canEditTenant(me, link.tenant) && (
        <Link className="btn" to={link.href}>
          {t("nb.monitor")}
        </Link>
      )}
    </>
  );
}

function DeviceFacts({ node, outside }: { node: TopologyNode; outside: boolean }) {
  const { t } = useI18n();
  const id = node.device_id!;
  const device = useAsync(() => api.get<Device>(`/devices/${id}`), [id, node.status]);
  const alerts = useAsync(() => api.get<Alert[]>(`/alerts${qs({ device: id, state: "open" })}`), [id, node.status]);
  useLive(["alert"], alerts.reload);
  const up = device.data?.uptime_s;
  // Staff looking at one customer may see the parent that the map leaves out;
  // its name comes from the device, which the server masks by the caller's scope.
  const { isStaff } = useSession();
  const parentId = isStaff && outside && node.reason === "parent_down" ? device.data?.parent_id : null;
  const parent = useAsync(() => (parentId ? api.get<Device>(`/devices/${parentId}`) : Promise.resolve(null)), [parentId]);
  // A parent outside the viewer's scope is never named (plan: held-device wording).
  const why = reasonText({ status_reason: node.reason, parent_outside_scope: outside }, t, isStaff ? { parent: parent.data?.hostname } : undefined);
  return (
    <>
      <Facts
        items={[
          [
            t("map.panel.status"),
            <>
              <StatusBadge status={node.status} />
              {why && <small>{why}</small>}
            </>,
          ],
          ["IP", <span className="mono">{node.ip}</span>],
          [t("map.panel.model"), node.model || "—"],
          [t("map.panel.uptime"), up && node.status !== "down" && node.status !== "unreachable" ? fmtDuration(up, t) : "—"],
        ]}
      />
      <h3 className="map-facts-head">{t("map.panel.alerts")}</h3>
      <ErrorNote error={alerts.error ?? device.error} />
      {alerts.data?.length === 0 && <p className="map-none">{t("map.panel.noAlerts")}</p>}
      <ul className="map-alerts">
        {alerts.data?.map((a) => (
          <li key={a.id}>
            <SevBadge sev={a.severity} />
            <span>{alertDescription(a, t)}</span>
          </li>
        ))}
      </ul>
      <Link className="btn" to={`/devices/${id}`}>
        {t("map.panel.open")}
      </Link>
    </>
  );
}

function LinkFacts({ edge, ends, name }: { edge: TopologyEdge; ends: [string, TopologyNode, string][]; name: (n: TopologyNode) => string }) {
  const { t } = useI18n();
  const rate = (v: number) => (edge.util === null && !v ? "—" : fmtBps(v));
  return (
    <Facts
      items={[
        ...ends.map(([role, n, port]): [string, ReactNode] => [
          role,
          <>
            {n.device_id ? <Link to={`/devices/${n.device_id}`}>{name(n)}</Link> : name(n)}
            <small>{port ? <span className="mono">{port}</span> : t("map.panel.port", { name: "—" })}</small>
          </>,
        ]),
        [t("map.panel.linkStatus"), t(`map.link.${edge.status}` as Key)],
        [t("map.panel.speed"), fmtSpeed(edge.speed_bps)],
        [t("map.panel.in"), rate(edge.in_bps)],
        [t("map.panel.out"), rate(edge.out_bps)],
        [t("map.panel.util"), edge.util === null ? "—" : `${Math.floor(edge.util)}%`],
        ...(edge.kind === "parent"
          ? [[t("map.panel.source"), t("map.parentLink")] as [string, ReactNode]]
          : [
              [t("map.panel.protocol"), edge.kind.toUpperCase()] as [string, ReactNode],
              ...(edge.parent ? [[t("map.panel.source"), t("map.parentLink")] as [string, ReactNode]] : []),
            ]),
      ]}
    />
  );
}
