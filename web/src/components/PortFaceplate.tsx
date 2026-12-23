// The front of a device (spec 9.1): every physical port as a button coloured
// by utilisation, with its figures on hover or focus. Devices that cannot be
// drawn get a short table of their ports instead.
import { useRef } from "react";
import { api, qs, type Port, type Series } from "../api";
import { useAsync } from "../hooks";
import { useI18n, type Key } from "../i18n";
import { fmtNum, fmtSpeed } from "../format";
import { faceplate, isPhysical, portColor, portName, shortPrefix, utilPercent, type FacePort, type PortColor, type Unit } from "./portLayout";
import { Tooltip } from "./ui/Tooltip";

const COLORS: PortColor[] = ["low", "mid", "high", "crit", "down", "admin", "unknown"];
/** The step of the 24h graph, in seconds: its samples are errors per minute. */
const STEP_24H = 300;

const up = (c: PortColor) => c !== "down" && c !== "admin";
const percent = (v: number) => `${fmtNum(v, v > 0 && v < 10 ? 1 : 0)}%`;
const mbps = (bps: number) => `${fmtNum(bps / 1e6, bps < 1e8 ? 1 : 0)} Mbps`;

type Errors = (ifIndex: number) => Promise<number | null>;

/** useErrorTotals reads the errors of one port over 24 h when asked, and keeps them for the length of one graph step. */
function useErrorTotals(deviceId: number): Errors {
  const cache = useRef(new Map<string, { at: number; total: Promise<number | null> }>());
  return (ifIndex) => {
    const key = `${deviceId}:${ifIndex}`;
    const kept = cache.current.get(key);
    if (kept && Date.now() - kept.at < STEP_24H * 1000) return kept.total;
    const total = api.get<Series[]>(`/devices/${deviceId}/graph${qs({ kind: "errors", range: "24h", ifindex: ifIndex })}`).then((series) => {
      const points = series.flatMap((s) => s.points);
      return points.length ? Math.round(points.reduce((sum, [, v]) => sum + (v * STEP_24H) / 60, 0)) : null;
    });
    // A failed read is tried again the next time.
    total.catch(() => cache.current.delete(key));
    cache.current.set(key, { at: Date.now(), total });
    return total;
  };
}

export function PortFaceplate({ deviceId, title, ports, selected, onPick }: {
  deviceId: number; title: string; ports: Port[]; selected?: number; onPick: (ifIndex: number) => void;
}) {
  const { t } = useI18n();
  const errors = useErrorTotals(deviceId);
  const face = faceplate(ports);
  if (!face) return <CompactPorts ports={ports} selected={selected} onPick={onPick} />;
  const jack = (cell: FacePort) => <Jack key={cell.port.id} cell={cell} on={cell.port.if_index === selected} onPick={onPick} errors={errors} />;
  return (
    <div className="face-wrap">
      <div className="face">
        {title && <p className="face-title">{title}</p>}
        {face.units.map((u) => (
          <FaceUnit key={u.id} unit={u} stacked={face.units.length > 1} jack={jack} />
        ))}
      </div>
      <ul className="face-legend" aria-label={t("face.legend")}>
        {COLORS.map((c) => (
          <li key={c}>
            <span className={`face-key port-${c}`} />
            {t(`face.${c}`)}
          </li>
        ))}
        <li>{t("face.bar")}</li>
      </ul>
    </div>
  );
}

function FaceUnit({ unit, stacked, jack }: { unit: Unit; stacked: boolean; jack: (cell: FacePort) => React.ReactNode }) {
  const { t } = useI18n();
  // Group names are only needed to tell several groups apart.
  const named = unit.main.length + unit.side.length > 1;
  return (
    <div className="face-unit" role="group" aria-label={stacked ? t("face.unit", { n: unit.id }) : undefined}>
      {stacked && <span className="face-caption face-unit-no">{t("face.unit", { n: unit.id })}</span>}
      {unit.main.map((g) => (
        // Wide enough for one block; the rest of the row is shared by block count.
        <div key={g.key} className="face-group face-main" style={{ flexGrow: g.blocks.length }}>
          {named && <span className="face-caption mono">{shortPrefix(g.prefix)}</span>}
          <div className="face-blocks">
            {g.blocks.map((b, i) => (
              <div key={i} className="face-block" style={{ gridTemplateColumns: `repeat(${b.top.length}, minmax(20px, 30px))`, flexBasis: b.top.length * 34 - 4 }}>
                {[b.top, b.bottom].flatMap((row, r) => row.map((cell, c) => (cell ? jack(cell) : <span key={`${r}:${c}`} />)))}
              </div>
            ))}
          </div>
        </div>
      ))}
      {unit.side.length > 0 && (
        <div className={unit.main.length ? "face-side face-side-right" : "face-side"}>
          {unit.side.map((g) => (
            <div key={g.key} className="face-group">
              {named && <span className="face-caption mono">{shortPrefix(g.prefix)}</span>}
              <div className="face-small">{g.ports.map(jack)}</div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function Jack({ cell, on, onPick, errors }: { cell: FacePort; on: boolean; onPick: (ifIndex: number) => void; errors: Errors }) {
  const { t } = useI18n();
  const { port, label } = cell;
  const color = portColor(port);
  const util = utilPercent(port);
  const state = up(color) && color !== "unknown" ? `${t(`face.${color}`)}, ${percent(util)}` : t(`face.${color}`);
  return (
    <Tooltip label={<PortTip port={port} errors={errors} />}>
      <button
        type="button"
        className={`jack port-${color}`}
        aria-label={`${portName(port)}, ${state}`}
        aria-pressed={on}
        onClick={() => onPick(port.if_index)}
      >
        {label}
        {/* The share of the speed in use, so that it does not rest on colour alone. */}
        {up(color) && color !== "unknown" && <span className="jack-bar" style={{ width: `${Math.min(100, util)}%` }} />}
      </button>
    </Tooltip>
  );
}

/** PortTip is mounted only while its tooltip shows, so the errors load on demand. */
function PortTip({ port, errors }: { port: Port; errors: Errors }) {
  const { t } = useI18n();
  const total = useAsync(() => errors(port.if_index), [port.if_index]);
  const color = portColor(port);
  const rate = (bps: number) => (port.speed_bps > 0 ? `${mbps(bps)} (${percent((bps / port.speed_bps) * 100)})` : mbps(bps));
  const rows: [Key, string][] = [
    ...(up(color) ? [] : [["col.status", t(`face.${color}`)] as [Key, string]]),
    ["col.speed", fmtSpeed(port.speed_bps)],
    ["col.out", rate(port.out_bps)],
    ["col.in", rate(port.in_bps)],
    ["face.errors", total.data != null ? String(total.data) : total.loading ? t("common.loading") : "—"],
  ];
  return (
    <span className="ptip">
      <span className="ptip-head">
        <strong className="mono">{portName(port)}</strong> {port.alias}
      </span>
      {rows.map(([k, v]) => (
        <span key={k} className="ptip-row">
          <span>{t(k)}</span>
          <strong className="num">{v}</strong>
        </span>
      ))}
    </span>
  );
}

function CompactPorts({ ports, selected, onPick }: { ports: Port[]; selected?: number; onPick: (ifIndex: number) => void }) {
  const { t } = useI18n();
  const physical = ports.filter(isPhysical);
  const list = physical.length ? physical : ports;
  return (
    <div className="face-table">
      <table className="table">
        <thead>
          <tr>
            <th>{t("col.port")}</th>
            <th>{t("col.status")}</th>
            <th className="r">{t("col.in")}</th>
            <th className="r">{t("col.out")}</th>
            <th className="r">{t("col.util")}</th>
          </tr>
        </thead>
        <tbody>
          {list.map((p) => {
            const color = portColor(p);
            return (
              <tr key={p.id} className={p.if_index === selected ? "row-on" : undefined}>
                <td>
                  <button type="button" className="linkish mono" aria-pressed={p.if_index === selected} onClick={() => onPick(p.if_index)}>
                    {portName(p)}
                  </button>
                </td>
                <td>{color === "down" || color === "admin" ? t(`face.${color}`) : t("port.up")}</td>
                <td className="r num">{mbps(p.in_bps)}</td>
                <td className="r num">{mbps(p.out_bps)}</td>
                <td className="r num">{up(color) && p.speed_bps > 0 ? percent(utilPercent(p)) : "—"}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
