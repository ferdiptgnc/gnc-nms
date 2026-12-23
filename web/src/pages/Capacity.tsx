// Laporan › Kapasitas: every series forecast to cross its threshold within 90
// days, soonest first. ?tab=capacity&tenant=ID.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api, qs, type ForecastKind, type Forecasts } from "../api";
import { useAsync } from "../hooks";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { ForecastHeadline } from "../components/ForecastHeadline";
import { ForecastSpark } from "../components/ForecastSpark";
import { IconRefresh } from "../components/icons";
import { Empty, ErrorNote, errText, Loading, PageHead, Select, useToast } from "../components/ui";
import { fmtCurrent, forecastRate, forecastState, forecastTitle, isCapped, MAX_FORECASTS } from "./forecastData";
import { fmtTarget } from "./reportData";

const KINDS: ("" | ForecastKind)[] = ["", "pool", "port", "memory"];

/** The job runs in the background; its result is read back once after this long. */
const RELOAD_AFTER_MS = 5000;

export function Capacity({ tabs }: { tabs: ReactNode }) {
  const { t, locale } = useI18n();
  const { me, isStaff, tenant: picked, tenants } = useSession();
  const toast = useToast();
  const [params, setParams] = useSearchParams();
  const [kind, setKind] = useState<"" | ForecastKind>("");
  const [busy, setBusy] = useState(false);
  // ?tenant=0 is "all customers" chosen here over the top bar's customer. A
  // customer's own users are scoped by the server.
  const tenant = !isStaff ? 0 : params.has("tenant") ? Number(params.get("tenant")) || 0 : picked;

  const withTenant = (value: number) => {
    const next = new URLSearchParams(params);
    next.set("tab", "capacity");
    next.set("tenant", String(value));
    return next;
  };

  // Picking another customer in the top bar takes over from this page's choice.
  const before = useRef(picked);
  useEffect(() => {
    if (before.current === picked) return;
    before.current = picked;
    if (isStaff && params.has("tenant")) setParams(withTenant(picked));
  }, [picked]);

  const view = `${tenant}-${kind}`;
  const list = useAsync(async () => ({ view, data: await api.get<Forecasts>(`/forecasts${qs({ tenant, kind, limit: MAX_FORECASTS })}`) }), [view]);
  // Never the previous view's rows under the new one's filters.
  const data = list.data?.view === view ? list.data.data : undefined;
  const state = data && forecastState(data, new Date(), t, locale);

  const reload = useRef(list.reload);
  reload.current = list.reload;
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const run = async () => {
    setBusy(true);
    try {
      await api.post("/forecasts/run");
      toast(t("fc.running"));
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => reload.current(), RELOAD_AFTER_MS);
    } catch (e) {
      toast(errText(e, t), "err");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="report">
      <h1 className="print-head">{t("fc.report")}</h1>
      <PageHead title={t("rep.title")}>
        <div className="fc-filter">
          <Select aria-label={t("fc.kind")} value={kind} options={KINDS.map((k) => ({ value: k, label: t(`fc.kind.${k || "all"}`) }))} onChange={setKind} />
        </div>
        {isStaff && (
          <div className="fc-filter fc-customer">
            <Select
              aria-label={t("common.tenant")}
              searchable
              value={tenant}
              options={[{ value: 0, label: t("tenant.all") }, ...tenants.map((x) => ({ value: x.id, label: x.name }))]}
              onChange={(v) => setParams(withTenant(v))}
            />
          </div>
        )}
        {me?.user.role === "platform_admin" && (
          <button type="button" className="btn" disabled={busy} onClick={() => void run()}>
            <IconRefresh />
            {t("fc.run")}
          </button>
        )}
      </PageHead>
      {tabs}
      <ErrorNote error={list.error} onRetry={list.reload} />
      {state?.note && <p className="fc-note">{state.note}</p>}
      {state?.warning && <p className="fc-stale">{state.warning}</p>}
      {state?.empty && <Empty>{state.empty}</Empty>}
      {!data ? (
        !list.error && <Loading />
      ) : data.items.length === 0 ? null : (
        <div className="table-wrap">
          <table className="table fc-table">
            <thead>
              <tr>
                <th>{t("rep.device")}</th>
                <th>{t("fc.col.item")}</th>
                <th className="r">{t("fc.col.current")}</th>
                <th className="r">{t("fc.col.threshold")}</th>
                <th>{t("fc.col.forecast")}</th>
                <th>{t("fc.col.rate")}</th>
                <th>{t("fc.col.trend")}</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((f) => (
                <tr key={f.id}>
                  <td className="fc-device">
                    <Link to={`/devices/${f.device_id}`} className="strong">
                      {f.hostname}
                    </Link>
                    {isStaff && !tenant && <span className="sub">{f.tenant_name}</span>}
                  </td>
                  <td className="fc-item">{forecastTitle(f, t)}</td>
                  <td className="r num fc-current" data-label={t("fc.col.current")}>
                    {fmtCurrent(f.current, f.threshold)}
                  </td>
                  <td className="r num fc-threshold" data-label={t("fc.col.threshold")}>
                    {fmtTarget(f.threshold)}
                  </td>
                  <td className="fc-forecast">
                    <ForecastHeadline forecast={f} timezone={data.timezone} />
                  </td>
                  <td className="fc-rate">{forecastRate(f, t)}</td>
                  <td className="fc-trend">
                    <ForecastSpark points={f.points} slope={f.slope_per_day} intercept={f.intercept} threshold={f.threshold} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && isCapped(data.items) && <p className="fc-capped">{t("fc.capped", { n: MAX_FORECASTS })}</p>}
    </div>
  );
}
