// /noc: the wall screen of the NOC (spec 9.5). Dark, outside the app frame,
// and useful without being touched: it rotates between the summary, the
// map and availability, and refetches on live events. One interval drives the clock, the alert
// timers, the rotation and the periodic refetch.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useLocation } from "react-router-dom";
import { api, qs, type Alert, type Availability, type Dashboard, type Device, type Port, type Topology } from "../api";
import { useAsync } from "../hooks";
import { useLive, useLiveStatus } from "../live";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtBps, fmtClock } from "../format";
import { IconActivity, IconAlertTriangle, IconBuilding, IconFileReport, IconHistory, IconNetwork, IconUser } from "../components/icons";
import { NetworkMap } from "../components/map/NetworkMap";
import { Achieved, DayLegend } from "../components/Availability";
import { DayBars } from "../components/DayBars";
import { Empty, ErrorNote, Led, Loading, SevBadge } from "../components/ui";
import { eventText, groupEvents, toRow, worstTenants, type ActionRow } from "./dashboardData";
import { fmtPct, fmtTarget, monthName } from "./reportData";
import { fmtTimer, nextScreen, orderTiles, parseNocQuery, SCREENS, startRotation, STATUS_ORDER, tileMode, wallOrder, type NocQuery, type Tile } from "./nocData";

/** Ports and traffic change without an event, so the screen also polls. */
const REFRESH_MS = 60_000;

const SEVERITY_LED = { critical: "down", warning: "warning", info: "unknown" } as const;

export function Noc() {
  const { search } = useLocation();
  // Another query is another screen: rotation and known alerts start over.
  return <Screen key={search} query={parseNocQuery(search)} />;
}

function Screen({ query }: { query: NocQuery }) {
  const { t, locale } = useI18n();
  const { isStaff, tenant: own, tenantName } = useSession();
  // Staff see all customers unless the address names one; a customer's user
  // only ever has their own.
  const tenant = isStaff ? (query.tenant ?? 0) : own;
  const scope = qs({ tenant });

  const dash = useAsync(() => api.get<Dashboard>(`/dashboard${scope}`), [tenant]);
  const alerts = useAsync(() => api.get<Alert[]>(`/alerts${qs({ tenant, state: "open", limit: 1000 })}`), [tenant]);
  const devices = useAsync(() => api.get<Device[]>(`/devices${scope}`), [tenant]);
  const topo = useAsync(() => api.get<Topology>(`/topology${scope}`), [tenant]);
  // Not on live events: the month's figures move slowly, the poll is enough.
  const avail = useAsync(() => api.get<Availability>(`/availability${scope}`), [tenant]);
  const reload = useCallback(() => {
    dash.reload();
    alerts.reload();
    devices.reload();
    topo.reload();
  }, [dash.reload, alerts.reload, devices.reload, topo.reload]);
  useLive(["device", "alert"], reload, 2000);

  const [now, setNow] = useState(() => Date.now());
  const [shown, setShown] = useState(() => ({ rot: startRotation(query, SCREENS), since: Date.now() }));
  const polled = useRef(Date.now());
  useEffect(() => {
    const id = window.setInterval(() => {
      const at = Date.now();
      setNow(at);
      setShown((s) => {
        const rot = nextScreen(s.rot, at - s.since);
        return rot === s.rot ? s : { rot, since: at };
      });
      if (at - polled.current >= REFRESH_MS) {
        polled.current = at;
        reload();
        avail.reload();
      }
    }, 1000);
    return () => window.clearInterval(id);
  }, [reload, avail.reload]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return;
      const el = e.target as Element;
      if (el.closest("input, textarea, select, [contenteditable]")) return;
      if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
        const step = e.key === "ArrowRight" ? 1 : SCREENS - 1;
        setShown((s) => ({ rot: { ...s.rot, screen: ((s.rot.screen - 1 + step) % SCREENS) + 1 }, since: Date.now() }));
      } else if (e.key === " ") {
        // Space on a link or button is that control's own key; a pinned screen stays.
        if (el.closest("a, button, [role=button]") || query.pinned) return;
        setShown((s) => ({ rot: { ...s.rot, paused: !s.rot.paused }, since: Date.now() }));
      } else if (e.key === "f" || e.key === "F") {
        // A browser may refuse (a TV's kiosk mode, an iframe): stay as we are.
        const done = document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen?.();
        done?.catch(() => {});
      } else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [query.pinned]);

  // An alert that was not there on the previous fetch flashes once.
  const known = useRef<Set<number> | null>(null);
  const [fresh, setFresh] = useState<Set<number>>(() => new Set());
  useEffect(() => {
    if (!alerts.data) return;
    const added = known.current ? alerts.data.filter((a) => !known.current!.has(a.id)).map((a) => a.id) : [];
    known.current = new Set(alerts.data.map((a) => a.id));
    if (added.length) setFresh((cur) => new Set([...cur, ...added]));
  }, [alerts.data]);
  const flashed = useCallback((id: number) => setFresh((cur) => new Set([...cur].filter((x) => x !== id))), []);

  const live = useLiveStatus();
  const error = dash.error ?? alerts.error ?? devices.error ?? topo.error;
  const stale = error ?? avail.error;
  const total = dash.data ? Object.values(dash.data.devices).reduce((n, v) => n + v, 0) : 0;
  const scopeName = tenant ? tenantName(tenant) : t("noc.allTenants");
  const date = new Date(now);
  const lang = locale === "en" ? "en-GB" : "id-ID";

  const map = useMemo(() => topo.data && <NetworkMap compact topology={topo.data} mode="status" editable={false} onSelect={() => {}} />, [topo.data]);

  let body: ReactNode;
  if (!dash.data || !alerts.data || !devices.data || !topo.data) {
    body = error ? <ErrorNote error={error} onRetry={reload} /> : <Loading />;
  } else if (total === 0) {
    body = <Empty>{t("dash.noDevices")}</Empty>;
  } else if (shown.rot.screen === 2) {
    body = (
      <section className="noc-panel noc-map" aria-label={t("map.title")}>
        {map}
      </section>
    );
  } else if (shown.rot.screen === 3) {
    body = avail.data ? (
      <AvailabilityBoard report={avail.data} />
    ) : avail.error ? (
      <ErrorNote error={avail.error} onRetry={avail.reload} />
    ) : (
      <Loading />
    );
  } else {
    body = (
      <Summary
        dash={dash.data}
        alerts={alerts.data}
        // The devices name their customers, so a customer added after this screen was opened gets a tile too.
        tiles={orderTiles([...new Map(devices.data.map((d) => [d.tenant_id, { id: d.tenant_id, name: d.tenant_name }])).values()], devices.data)}
        topology={topo.data}
        now={now}
        fresh={fresh}
        onFlashed={flashed}
      />
    );
  }

  return (
    <div className="noc">
      <header className="noc-head">
        <Link className="noc-logo" to="/" aria-label={t("app.backHome")} title={t("app.backHome")}>
          <IconNetwork size={20} />
        </Link>
        <div className="noc-name">
          <h1>{t("noc.title")}</h1>
          <p>{dash.data && topo.data ? t("noc.scope", { scope: scopeName, n: total, m: topo.data.sites.length }) : scopeName}</p>
        </div>
        {(stale || live === "down") && (
          <p className="noc-stale" role="status">
            <IconAlertTriangle />
            {t(stale ? "noc.stale" : "noc.offline")}
          </p>
        )}
        <p className="noc-screens">
          {t("noc.screen", { x: shown.rot.screen, y: shown.rot.total })}
          {shown.rot.paused && !query.pinned && `, ${t("noc.paused")}`}
          {Array.from({ length: shown.rot.total }, (_, i) => (
            <span key={i} className={i + 1 === shown.rot.screen ? "on" : undefined} aria-hidden="true" />
          ))}
        </p>
        <div className="noc-clock">
          <time>{date.toLocaleTimeString(lang, { timeZone: "Asia/Jakarta", hourCycle: "h23" })}</time>
          <p>{date.toLocaleDateString(lang, { timeZone: "Asia/Jakarta", weekday: "long", day: "numeric", month: "long", year: "numeric" })}, WIB</p>
        </div>
      </header>
      <main className="noc-body">{body}</main>
    </div>
  );
}

/**
 * useClipped hides the children of a fixed-height list that do not fit whole and
 * says how many those are: a wall screen cannot be scrolled. It measures after
 * every render (the clock renders once a second), because a row can grow while
 * the list keeps its size: longer status words, a new window size.
 */
function useClipped<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [hidden, setHidden] = useState(0);
  const measure = useCallback(() => {
    const el = ref.current;
    if (!el) return setHidden(0);
    const bottom = el.getBoundingClientRect().bottom + 1;
    let n = 0;
    for (const child of el.children as HTMLCollectionOf<HTMLElement>) {
      const cut = child.getBoundingClientRect().bottom > bottom;
      child.style.visibility = cut ? "hidden" : "";
      if (cut) n++;
    }
    setHidden(n);
  }, []);
  useLayoutEffect(measure);
  // A web font that arrives late changes the row heights without a render.
  useEffect(() => {
    let mounted = true;
    void document.fonts.ready.then(() => mounted && measure());
    return () => {
      mounted = false;
    };
  }, [measure]);
  return [ref, hidden] as const;
}

function Summary({
  dash,
  alerts,
  tiles,
  topology,
  now,
  fresh,
  onFlashed,
}: {
  dash: Dashboard;
  alerts: Alert[];
  tiles: Tile[];
  topology: Topology;
  now: number;
  fresh: Set<number>;
  onFlashed: (id: number) => void;
}) {
  const { t, locale } = useI18n();
  const rows = wallOrder(alerts).map((a) => toRow(a, t));
  const [list, moreAlerts] = useClipped<HTMLUListElement>();
  const [grid, moreTiles] = useClipped<HTMLUListElement>();
  const counts = (["down", "unreachable", "warning", "flapping", "up"] as const).filter((s) => s !== "flapping" || dash.devices.flapping);
  const events = groupEvents(dash.events).slice(0, 8);

  return (
    <>
      <ul className="noc-counts">
        {counts.map((s) => (
          <li key={s} className={dash.devices[s] && s === "down" ? "noc-panel is-down" : "noc-panel"}>
            <span>
              <Led status={s} />
              {t(`status.${s}`)}
            </span>
            <strong>{dash.devices[s] ?? 0}</strong>
          </li>
        ))}
        {/* The month's availability stands right after Up. */}
        {dash.availability && <AvailabilityCount availability={dash.availability} />}
      </ul>
      <div className="noc-cols">
        <div className="noc-left">
          <section className="noc-panel noc-alerts">
            <header>
              <IconAlertTriangle />
              <h2>{t("noc.alerts")}</h2>
              <p>{moreAlerts ? t("noc.more", { n: moreAlerts }) : rows.length > 1 && t("noc.alertsOrder")}</p>
            </header>
            {rows.length === 0 ? (
              <p className="noc-none">{t("al.empty")}</p>
            ) : (
              <ul ref={list}>
                {rows.map((r) => (
                  <NocAlert key={r.key} row={r} topology={topology} now={now} fresh={fresh.has(r.alert.id)} onFlashed={onFlashed} />
                ))}
              </ul>
            )}
          </section>
          <section className="noc-panel noc-links">
            <header>
              <IconActivity />
              <h2>{t("noc.busiest")}</h2>
            </header>
            {dash.busiest_ports.length === 0 ? (
              <p className="noc-none">{t("noc.noTraffic")}</p>
            ) : (
              <ul>
                {dash.busiest_ports.map((p) => (
                  <BusyPort key={p.id} port={p} />
                ))}
              </ul>
            )}
          </section>
        </div>
        <section className="noc-panel noc-tenants">
          <header>
            <IconBuilding />
            <h2>{t("noc.customers")}</h2>
            <p>{moreTiles ? t("noc.more", { n: moreTiles }) : t("noc.customersNote")}</p>
          </header>
          <ul ref={grid}>
            {tiles.map((tile) => (
              <CustomerTile key={tile.id} tile={tile} sites={topology.sites.filter((s) => s.tenant_id === tile.id).length} />
            ))}
          </ul>
        </section>
      </div>
      <footer className="noc-ticker">
        <IconHistory />
        <ul aria-label={t("noc.events")}>
          {events.map((e) => {
            const message = eventText(e, t);
            const names = e.devices.map((d) => d.name).filter((n) => !message.includes(n));
            // A reboot of the whole rack is one event: count it, do not list it.
            const who = names.length > 3 ? t("map.devices", { n: names.length }) : names.join(", ");
            return (
              <li key={e.key}>
                <strong>{fmtClock(e.at, locale)}</strong> {who && `${who}: `}
                {message}
              </li>
            );
          })}
        </ul>
      </footer>
    </>
  );
}

function AvailabilityCount({ availability: a }: { availability: NonNullable<Dashboard["availability"]> }) {
  const { t, locale } = useI18n();
  const note = a.target !== null ? t("dash.strip.target", { target: fmtTarget(a.target) }) : a.achieved !== null && t("dash.strip.below", { n: a.below });
  const below = a.achieved !== null && a.target !== null && a.achieved < a.target;
  return (
    <li className="noc-panel noc-avail">
      <span>
        <IconFileReport />
        {t("dash.strip.availability", { month: monthName(a.month, locale) })}
      </span>
      <p>
        {below ? (
          <strong>
            <Achieved value={a.achieved} target={a.target!} />
          </strong>
        ) : (
          <strong>{fmtPct(a.achieved, a.target ?? 100)}</strong>
        )}
        <small>{note}</small>
      </p>
    </li>
  );
}

/** Screen 3: every customer of the scope, the worst first; those that do not fit are counted. */
function AvailabilityBoard({ report }: { report: Availability }) {
  const { t, locale } = useI18n();
  const rows = worstTenants(report.tenants, report.tenants.length);
  const [list, more] = useClipped<HTMLUListElement>();
  return (
    <section className="noc-panel noc-sla">
      <header>
        <IconFileReport />
        <h2>{t("dash.strip.availability", { month: monthName(report.month, locale) })}</h2>
        <DayLegend />
        <p>{t("noc.availNote")}</p>
      </header>
      <ul ref={list}>
        {rows.map((x) => (
          <li key={x.tenant_id}>
            <div>
              <h3>{x.name}</h3>
              <p className="noc-sub">{t("dash.strip.target", { target: fmtTarget(x.target) })}</p>
            </div>
            <DayBars compact days={x.days} target={x.target} label={t("rep.days", { name: x.name })} />
            <strong>
              <Achieved value={x.achieved} target={x.target} />
            </strong>
          </li>
        ))}
      </ul>
      {more > 0 && <p className="noc-sla-more">{t("noc.moreTenants", { n: more })}</p>}
    </section>
  );
}

function NocAlert({ row, topology, now, fresh, onFlashed }: { row: ActionRow; topology: Topology; now: number; fresh: boolean; onFlashed: (id: number) => void }) {
  const { t, locale } = useI18n();
  const a = row.alert;
  // The alert does not carry the location; the map's site key does ("tenantId|location").
  const location = topology.nodes.find((n) => n.device_id === a.device_id)?.site.split("|").slice(1).join("|");
  const held = row.rootCause ? row.rootCause.held.length + row.rootCause.hidden : 0;
  return (
    <li className={`sev-${a.severity}${fresh ? " is-new" : ""}`} onAnimationEnd={() => onFlashed(a.id)}>
      <Led status={SEVERITY_LED[a.severity]} />
      <div>
        <h3>
          {a.device_name ?? a.tenant_name} <SevBadge sev={a.severity} />
        </h3>
        <p>{row.description}</p>
        <p className="noc-sub">
          {location ? `${a.tenant_name}, ${location}` : a.tenant_name}
          {held > 0 && `. ${t("noc.held", { n: held })}`}
        </p>
        {a.state === "acknowledged" && a.acked_at && (
          <p className="noc-acked">
            <IconUser />
            {t("dash.ackedAt", { who: a.acked_by_name || a.acked_by_email || "", at: fmtClock(a.acked_at, locale) })}
          </p>
        )}
      </div>
      <div className="noc-timer">
        <span className="mono">{fmtTimer((now - Date.parse(a.started_at)) / 1000, t)}</span>
        <small>{t("noc.since", { at: fmtClock(a.started_at, locale) })}</small>
      </div>
    </li>
  );
}

function BusyPort({ port }: { port: Port }) {
  const { t } = useI18n();
  const out = port.out_bps > port.in_bps;
  const bps = Math.max(port.in_bps, port.out_bps);
  const share = port.speed_bps > 0 ? (bps / port.speed_bps) * 100 : 0;
  return (
    <li>
      <span className="noc-port">
        {port.device_name} <span className="mono">{port.name}</span>
      </span>
      <span className={out ? "noc-meter is-out" : "noc-meter"} aria-hidden="true">
        <span style={{ width: `${Math.min(100, share)}%` }} />
      </span>
      <strong>{Math.floor(share)}%</strong>
      <span className="noc-sub">
        {fmtBps(bps)} {t(out ? "noc.out" : "noc.in")}
      </span>
    </li>
  );
}

function CustomerTile({ tile, sites }: { tile: Tile; sites: number }) {
  const { t } = useI18n();
  const worst = STATUS_ORDER.find((s) => tile.counts[s])!;
  const problems = STATUS_ORDER.filter((s) => s !== "up" && tile.counts[s]);
  const words = problems.length ? problems.map((s) => `${tile.counts[s]} ${t(`status.${s}`).toLowerCase()}`).join(", ") : t("noc.allUp");
  const tone = tile.counts.down ? " is-down" : tile.counts.warning || tile.counts.unreachable || tile.counts.flapping ? " is-warn" : "";
  return (
    <li className={`noc-tile${tone}`}>
      <h3>
        <Led status={worst} />
        <span>{tile.name}</span>
      </h3>
      <p className="noc-sub">{t("noc.tileSub", { m: sites, n: tile.devices.length })}</p>
      <p className="noc-words">{words}</p>
      {tileMode(tile.devices.length) === "cells" ? (
        <div className="noc-cells" aria-hidden="true">
          {tile.devices.map((d) => (
            <span key={d.id} className={`st-${d.status}`} />
          ))}
        </div>
      ) : (
        <div className="noc-share" aria-hidden="true">
          {STATUS_ORDER.filter((s) => tile.counts[s]).map((s) => (
            <span key={s} className={`st-${s}`} style={{ flexGrow: tile.counts[s] }} />
          ))}
        </div>
      )}
    </li>
  );
}
