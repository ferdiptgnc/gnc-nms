// The Klien tab of a device: the clients read from it by DHCP, hotspot,
// wireless and CAPsMAN, and the use of its DHCP pools. Filtering happens here;
// nothing is asked of the server. The table itself is shared with the Cari
// klien page.
import { useState } from "react";
import { Link } from "react-router-dom";
import type { Client, ClientPool, ClientSource, DeviceClients } from "../api";
import { useI18n } from "../i18n";
import { SOURCES, clientState, expiryText, filterClients, poolView, seenText, sourceCounts, staleNote } from "./clientData";
import { Empty, Led, Panel, Segmented } from "./ui";

export function ClientsTab({ data }: { data: DeviceClients }) {
  const { t, locale } = useI18n();
  const [q, setQ] = useState("");
  const [source, setSource] = useState<ClientSource | "">("");
  const [showGone, setShowGone] = useState(false);
  const counts = sourceCounts(data.clients, showGone);
  // A chip that has nothing left to show goes away, and its filter with it.
  const active = source && counts[source] > 0 ? source : "";
  const rows = filterClients(data.clients, { q, source: active, showGone });
  const now = new Date();
  const notes = data.sources
    .map((s) => ({ source: s.source, failed: !!s.last_error, text: staleNote(s, t, locale, now) }))
    .filter((n) => n.text);
  const chips: (ClientSource | "")[] = ["", ...SOURCES.filter((s) => counts[s] > 0)];
  // An empty table offers the step that can fill it again.
  const emptyAction =
    q || active ? (
      <button
        type="button"
        className="btn"
        onClick={() => {
          setQ("");
          setSource("");
        }}
      >
        {t("cs.clear")}
      </button>
    ) : !showGone && data.clients.length > 0 ? (
      <button type="button" className="btn" onClick={() => setShowGone(true)}>
        {t("cl.showGone")}
      </button>
    ) : undefined;

  return (
    <section>
      <div className="filters">
        <input type="search" className="search" placeholder={t("cl.search")} aria-label={t("cl.search")} value={q} onChange={(e) => setQ(e.target.value)} />
        <Segmented<ClientSource | "">
          label={t("cl.col.source")}
          value={active}
          onChange={setSource}
          items={chips.map((s) => ({ id: s, label: s ? t(`cl.src.${s}`) : t("cl.all"), count: counts[s || "all"] }))}
        />
        <label className="check">
          <input type="checkbox" checked={showGone} onChange={(e) => setShowGone(e.target.checked)} />
          {t("cl.showGone")}
        </label>
      </div>
      {notes.map((n) => (
        <p key={n.source} className={n.failed ? "field-err" : "field-warn"}>
          {n.text}
        </p>
      ))}
      {data.pools.length > 0 && <Pools pools={data.pools} />}
      {data.truncated && <p className="muted small">{t("cl.truncated", { n: data.clients.length })}</p>}
      {rows.length === 0 ? (
        <Empty action={emptyAction}>{t("cl.empty")}</Empty>
      ) : (
        <ClientTable clients={rows} />
      )}
    </section>
  );
}

/** The use of a device's DHCP pools: one row each, with a meter that turns amber from 90%. */
function Pools({ pools }: { pools: ClientPool[] }) {
  const { t } = useI18n();
  return (
    <div className="pools">
      <Panel title={t("cl.pools")}>
        <ul className="pool-list">
          {pools.map((p) => {
            const v = poolView(p, t);
            return (
              <li key={p.name}>
                <span>{p.name}</span>
                <span className="num">{v.use}</span>
                <span className={v.hot ? "util hot" : "util"}>
                  <span className="util-bar" style={{ width: `${v.width}%` }} />
                  <span className="num">{v.percent}</span>
                </span>
              </li>
            );
          })}
        </ul>
      </Panel>
    </div>
  );
}

/** The client rows. The search across devices adds the device and, for staff, the customer. */
export function ClientTable({ clients, showDevice, showTenant }: { clients: Client[]; showDevice?: boolean; showTenant?: boolean }) {
  const { t, locale } = useI18n();
  const now = new Date();
  return (
    <div className="table-wrap">
      <table className="table">
        <thead>
          <tr>
            <th>{t("cl.col.status")}</th>
            <th>{t("cl.col.name")}</th>
            <th>{t("cl.col.ip")}</th>
            <th>{t("cl.col.mac")}</th>
            <th>{t("cl.col.source")}</th>
            <th>{t("cl.col.expires")}</th>
            <th>{t("cl.col.seen")}</th>
            {showDevice && <th>{t("cs.col.device")}</th>}
            {showTenant && <th>{t("cs.col.tenant")}</th>}
          </tr>
        </thead>
        <tbody>
          {clients.map((c) => {
            const state = clientState(c, now);
            // Old data: connected when last seen, but nothing has refreshed it since.
            const st = state === "on" ? "up" : state === "old" ? "unreachable" : "unknown";
            return (
              <tr key={c.id}>
                <td>
                  <span className={`status st-${st}`}>
                    <Led status={st} />
                    {t(`cl.${state}`)}
                  </span>
                </td>
                <td>{c.name || "—"}</td>
                <td className="mono">{c.ip || "—"}</td>
                <td className="mono">{c.mac}</td>
                <td>{t(`cl.src.${c.source}`)}</td>
                <td className="num">{expiryText(c, now, t, locale)}</td>
                <td className="num">{seenText(c.last_seen, now, t, locale)}</td>
                {showDevice && (
                  <td>
                    <Link to={`/devices/${c.device_id}?tab=clients`}>{c.device_name}</Link>
                  </td>
                )}
                {showTenant && <td className="nowrap">{c.tenant_name}</td>}
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
