// Who is cabled to this device (spec 12.2): the Tetangga tab and the short
// list on the overview. An entry outside the viewer's scope shows only what
// the device itself reported: no link, no status and nothing to add.
import { Link } from "react-router-dom";
import type { Neighbor } from "../api";
import { fmtTime } from "../format";
import { useI18n } from "../i18n";
import { neighborKind, sortNeighbors } from "./neighborsData";
import { Empty, Panel, StatusBadge } from "./ui";

/** How many the overview lists. */
const SHOWN = 5;

function NeighborName({ row }: { row: Neighbor }) {
  const { t } = useI18n();
  const kind = neighborKind(row);
  if (kind === "linked") {
    return (
      <span className="nb-name">
        <Link to={`/devices/${row.remote_device_id}`}>{row.remote_name}</Link>
        <StatusBadge status={row.remote_status} />
      </span>
    );
  }
  if (kind === "masked") return <span className="nb-name">{row.remote_name}</span>;
  return (
    <span className="nb-name">
      {row.remote_name}
      <span className="tag">{t("nb.unmonitored")}</span>
      {row.monitor_url && (
        <Link className="btn" to={row.monitor_url}>
          {t("nb.monitor")}
        </Link>
      )}
    </span>
  );
}

export function NeighborsTab({ rows }: { rows: Neighbor[] }) {
  const { t, locale } = useI18n();
  if (!rows.length) return <Empty>{t("nb.empty")}</Empty>;
  return (
    <div className="table-wrap">
      <table className="table">
        <thead>
          <tr>
            <th>{t("nb.col.localPort")}</th>
            <th>{t("nb.col.neighbor")}</th>
            <th>{t("nb.col.remotePort")}</th>
            <th>{t("nb.col.protocol")}</th>
            <th>IP</th>
            <th>{t("nb.col.platform")}</th>
            <th>{t("nb.col.lastSeen")}</th>
          </tr>
        </thead>
        <tbody>
          {sortNeighbors(rows).map((n) => (
            <tr key={n.id} className={n.missing ? "row-off" : undefined}>
              <td className="mono">{n.local_port || "—"}</td>
              <td>
                <NeighborName row={n} />
                {n.missing && <small className="nb-gone">{t("nb.gone", { waktu: fmtTime(n.last_seen, locale) })}</small>}
              </td>
              <td className="mono">{n.remote_port || "—"}</td>
              <td>
                <span className="nb-protocols">
                  {n.protocols.map((p) => (
                    <span key={p} className="tag">
                      {p.toUpperCase()}
                    </span>
                  ))}
                </span>
              </td>
              <td className="mono">{n.remote_mgmt_ip || "—"}</td>
              <td>{n.remote_platform || "—"}</td>
              <td>{fmtTime(n.last_seen, locale)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** The neighbours that are there now; nothing at all when there are none. */
export function NeighborsPanel({ rows, onAll }: { rows: Neighbor[]; onAll: () => void }) {
  const { t } = useI18n();
  const present = sortNeighbors(rows.filter((n) => !n.missing));
  if (!present.length) return null;
  return (
    <Panel
      flush
      title={t("nb.connected")}
      actions={
        <button type="button" className="linkish" onClick={onAll}>
          {t("nb.all")}
        </button>
      }
    >
      <ul className="nb-list">
        {present.slice(0, SHOWN).map((n) => (
          <li key={n.id}>
            <NeighborName row={n} />
            <span className="nb-ports mono">
              {n.local_port || "—"} ↔ {n.remote_port || "—"}
            </span>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
