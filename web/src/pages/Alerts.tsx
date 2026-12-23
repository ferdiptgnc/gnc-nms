// Alert: the open, acknowledged and resolved alerts, with their root cause.
import { useState } from "react";
import { api, qs, type Alert } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useLive } from "../live";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { AlertRow, useAck } from "../components/AlertRow";
import { IconSearch } from "../components/icons";
import { ErrorNote, Loading, PageHead, Tabs } from "../components/ui";
import { filterAlerts, mergeAlerts, needsAction, toRow, type AlertTab } from "./dashboardData";

const TABS: { id: AlertTab; label: Key; empty: Key }[] = [
  { id: "active", label: "al.active", empty: "al.empty" },
  { id: "acked", label: "al.acked", empty: "al.emptyAcked" },
  { id: "resolved", label: "al.resolved", empty: "al.emptyResolved" },
];

export function Alerts() {
  const { t } = useI18n();
  const { scope, me } = useSession();
  const [tab, setTab] = useState<AlertTab>("active");
  const [q, setQ] = useState("");
  // Two requests, so that a long history never pushes an open alert off the
  // list. 1000 is the API's maximum.
  const list = useAsync(async () => {
    const get = (state: string, limit: number) => api.get<Alert[]>(`/alerts${qs({ ...scope, state, limit })}`);
    const [open, resolved] = await Promise.all([get("open", 1000), get("resolved", 500)]);
    return mergeAlerts(open, resolved);
  }, [scope]);
  useLive(["alert"], list.reload);
  // Running durations are computed on render.
  const [, setNow] = useState(0);
  useInterval(() => setNow(Date.now()), 30_000);
  const ack = useAck(list.reload);

  const head = <PageHead title={t("al.title")} />;
  if (!list.data) {
    return (
      <>
        {head}
        {list.error ? <ErrorNote error={list.error} onRetry={list.reload} /> : <Loading />}
      </>
    );
  }

  const found = (id: AlertTab) => filterAlerts(list.data!, id, q, t);
  const shown = found(tab);
  // Open alerts are listed in the order to work on them; resolved ones keep the
  // merged order, newest first.
  const rows = tab === "resolved" ? shown.map((a) => toRow(a, t)) : needsAction(shown, t);

  return (
    <>
      {head}
      <Tabs<AlertTab> value={tab} onChange={setTab} items={TABS.map((x) => ({ id: x.id, label: t(x.label), count: found(x.id).length }))} />
      <ErrorNote error={list.error} onRetry={list.reload} />
      <section className="pnl" aria-label={t(TABS.find((x) => x.id === tab)!.label)}>
        <div className="dbar">
          <label className="dsearch">
            <IconSearch />
            <input type="search" aria-label={t("al.search")} placeholder={t("al.search")} value={q} onChange={(e) => setQ(e.target.value)} />
          </label>
        </div>
        {rows.length > 0 ? (
          <ul className="act-list">
            {rows.map((r) => (
              <AlertRow key={r.key} row={r} canAck={!!me?.can_ack} onAck={ack} showDetails />
            ))}
          </ul>
        ) : q.trim() ? (
          <div className="act-none">
            <p>{t("al.noMatch", { q: q.trim() })}</p>
            <button type="button" className="btn btn-small" onClick={() => setQ("")}>
              {t("al.clearSearch")}
            </button>
          </div>
        ) : (
          <p className="act-none">{t(TABS.find((x) => x.id === tab)!.empty)}</p>
        )}
      </section>
    </>
  );
}
