// The Klien tab of a device: the clients read from it by DHCP, hotspot,
// wireless and CAPsMAN. Filtering happens here; nothing is asked of the server.
import { useState } from "react";
import type { ClientSource, DeviceClients } from "../api";
import { useI18n } from "../i18n";
import { SOURCES, expiryText, filterClients, seenText, sourceCounts, staleNote } from "./clientData";
import { Empty, Led } from "./ui";

export function ClientsTab({ data }: { data: DeviceClients }) {
  const { t, locale } = useI18n();
  const [q, setQ] = useState("");
  const [source, setSource] = useState<ClientSource | "">("");
  const [showGone, setShowGone] = useState(false);
  const counts = sourceCounts(data.clients, showGone);
  // A chip that has nothing left to show goes away, and its filter with it.
  const active = source && counts[source] > 0 ? source : "";
  const rows = filterClients(data.clients, { q, source: active, showGone });
  const notes = data.sources.map((s) => ({ source: s.source, text: staleNote(s, t, locale) })).filter((n) => n.text);
  const now = new Date();
  const chips: (ClientSource | "")[] = ["", ...SOURCES.filter((s) => counts[s] > 0)];

  return (
    <section>
      <div className="filters">
        <input type="search" className="search" placeholder={t("cl.search")} aria-label={t("cl.search")} value={q} onChange={(e) => setQ(e.target.value)} />
        <div className="seg" role="group" aria-label={t("cl.col.source")}>
          {chips.map((s) => (
            <button key={s} type="button" aria-pressed={active === s} className={active === s ? "on" : ""} onClick={() => setSource(s)}>
              {s ? t(`cl.src.${s}`) : t("cl.all")}
              <span className="tab-count">{counts[s || "all"]}</span>
            </button>
          ))}
        </div>
        <label className="check">
          <input type="checkbox" checked={showGone} onChange={(e) => setShowGone(e.target.checked)} />
          {t("cl.showGone")}
        </label>
      </div>
      {notes.map((n) => (
        <p key={n.source} className="field-err">
          {n.text}
        </p>
      ))}
      {data.truncated && <p className="muted small">{t("cl.truncated", { n: data.clients.length })}</p>}
      {rows.length === 0 ? (
        <Empty>{t("cl.empty")}</Empty>
      ) : (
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
              </tr>
            </thead>
            <tbody>
              {rows.map((c) => {
                const st = c.connected ? "up" : "unknown";
                return (
                  <tr key={c.id}>
                    <td>
                      <span className={`status st-${st}`}>
                        <Led status={st} />
                        {t(c.connected ? "cl.on" : "cl.off")}
                      </span>
                    </td>
                    <td>{c.name || "—"}</td>
                    <td className="mono">{c.ip || "—"}</td>
                    <td className="mono">{c.mac}</td>
                    <td>{t(`cl.src.${c.source}`)}</td>
                    <td className="num">{expiryText(c, now, t, locale)}</td>
                    <td className="num">{seenText(c.last_seen, now, t, locale)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
