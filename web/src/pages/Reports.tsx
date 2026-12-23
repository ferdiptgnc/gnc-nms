// Laporan: the monthly availability of each customer and its devices, and the
// capacity forecast (Capacity.tsx). The URL holds the view:
// ?tab=availability&month=YYYY-MM&tenant=ID, or ?tab=capacity&tenant=ID.
import { useEffect, useRef, type ReactNode } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { api, qs, type Availability, type TenantAvailability, type TenantMonth } from "../api";
import { useAsync } from "../hooks";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtDuration } from "../format";
import { Achieved, DayLegend } from "../components/Availability";
import { DayBars } from "../components/DayBars";
import { IconDownload, IconPrinter } from "../components/icons";
import { Breadcrumb, Empty, ErrorNote, Led, Loading, PageHead, Panel, Select, Tabs, Tooltip } from "../components/ui";
import { Capacity } from "./Capacity";
import { fmtDate, fmtInstant, fmtTarget, monthOptions, reasonLabel } from "./reportData";

export function Reports() {
  const { t } = useI18n();
  const [params, setParams] = useSearchParams();
  const tab = params.get("tab") === "capacity" ? "capacity" : "availability";
  const tabs = (
    <Tabs
      value={tab}
      onChange={(id) => {
        const next = new URLSearchParams(params);
        next.set("tab", id);
        setParams(next);
      }}
      items={[
        { id: "availability", label: t("rep.availability") },
        { id: "capacity", label: t("fc.tab") },
      ]}
    />
  );
  return tab === "capacity" ? <Capacity tabs={tabs} /> : <AvailabilityReport tabs={tabs} />;
}

function AvailabilityReport({ tabs }: { tabs: ReactNode }) {
  const { t, locale } = useI18n();
  const { isStaff, tenant: picked, scope, tenantName } = useSession();
  const [params, setParams] = useSearchParams();
  // "" is the current month, which the server decides in its own timezone.
  const asked = params.get("month") ?? "";
  // A customer's own users only ever see their own report.
  const tenant = isStaff ? Number(params.get("tenant")) || 0 : picked;

  // One request for the view, tagged so a previous view's answer is never shown.
  const view = `${tenant || `all-${scope.tenant ?? 0}`}-${asked}`;
  const report = useAsync(async () => {
    const data = tenant
      ? await api.get<TenantAvailability>(`/availability/${tenant}${qs({ month: asked })}`)
      : await api.get<Availability>(`/availability${qs({ month: asked, tenant: scope.tenant })}`);
    return { view, data };
  }, [view]);
  const data = report.data?.view === view ? report.data.data : undefined;
  // The timezone is the server's, so any answer has it.
  const timezone = report.data?.data.timezone;
  const month = asked || data?.month || "";
  const months = monthOptions(new Date(), timezone, undefined, locale);
  const monthLabel = months.find((m) => m.value === month)?.label ?? month;

  const withParam = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    next.set("tab", "availability");
    if (value) next.set(key, value);
    else next.delete(key);
    return next;
  };

  // Picking another customer in the top bar moves an open detail along.
  const before = useRef(picked);
  useEffect(() => {
    if (before.current === picked) return;
    before.current = picked;
    if (isStaff && params.has("tenant")) setParams(withParam("tenant", picked ? String(picked) : ""));
  }, [picked]);

  // The customer of the report, as the print header and the CSV name it.
  const subject = tenant || scope.tenant || 0;
  const csv = `/api/v1/availability.csv${qs({ month, tenant: subject })}`;

  return (
    <div className="report">
      <h1 className="print-head">{t("rep.printTitle", { name: subject ? tenantName(subject) : t("tenant.all"), month: monthLabel })}</h1>
      <PageHead title={t("rep.title")}>
        <div className="report-month">
          <Select aria-label={t("rep.month")} value={month} options={months} placeholder={t("common.loading")} onChange={(v) => setParams(withParam("month", v))} />
        </div>
        <a className="btn" href={csv} download>
          <IconDownload />
          {t("rep.csv")}
        </a>
        <button type="button" className="btn" onClick={() => window.print()}>
          <IconPrinter />
          {t("rep.print")}
        </button>
      </PageHead>
      {tabs}
      {tenant ? (
        <Detail
          report={data && "devices" in data ? data : undefined}
          error={report.error}
          reload={report.reload}
          back={isStaff ? `?${withParam("tenant", "")}` : undefined}
        />
      ) : (
        <Customers
          list={data && "tenants" in data ? data : undefined}
          error={report.error}
          reload={report.reload}
          link={(id) => `?${withParam("tenant", String(id))}`}
        />
      )}
    </div>
  );
}

type Answer = { error: unknown; reload: () => void };

function OutageLabel() {
  const { t } = useI18n();
  return (
    <Tooltip label={t("rep.outageTip")}>
      <span className="report-tip" tabIndex={0}>
        {t("rep.outage")}
      </span>
    </Tooltip>
  );
}

/** Lama gangguan; "—" where nothing was monitored, so 0 always means no outage. */
function outage(x: TenantMonth, t: ReturnType<typeof useI18n>["t"]): string {
  return x.achieved === null ? "—" : fmtDuration(x.outage_s, t);
}

function Customers({ list, error, reload, link }: Answer & { list?: Availability; link: (id: number) => string }) {
  const { t } = useI18n();
  const navigate = useNavigate();
  if (!list) return error ? <ErrorNote error={error} onRetry={reload} /> : <Loading />;
  if (!list.tenants.length) return <Empty>{t("rep.noCustomers")}</Empty>;
  return (
    <>
      <ErrorNote error={error} onRetry={reload} />
      <DayLegend />
      <div className="table-wrap">
        <table className="table">
          <thead>
            <tr>
              <th>{t("common.tenant")}</th>
              <th className="r">{t("rep.target")}</th>
              <th>{t("rep.daily")}</th>
              <th className="r">{t("rep.achieved")}</th>
              <th className="r">
                <OutageLabel />
              </th>
            </tr>
          </thead>
          <tbody>
            {list.tenants.map((x) => (
              // The name is the link for the keyboard; the row follows the pointer.
              <tr key={x.tenant_id} className="report-row" onClick={(e) => !(e.target as Element).closest("a") && navigate(link(x.tenant_id))}>
                <td>
                  <Link to={link(x.tenant_id)} className="strong">
                    {x.name}
                  </Link>
                  {x.achieved === null && <span className="sub">{t("rep.noData")}</span>}
                  {x.data_from && <DataFrom date={x.data_from} />}
                </td>
                <td className="r num">{fmtTarget(x.target)}</td>
                <td className="report-bars">
                  <DayBars compact days={x.days} target={x.target} label={t("rep.days", { name: x.name })} />
                </td>
                <td className="r num">
                  <Achieved value={x.achieved} target={x.target} />
                </td>
                <td className="r num">{outage(x, t)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

function DataFrom({ date }: { date: string }) {
  const { t, locale } = useI18n();
  return <span className="sub">{t("rep.dataFrom", { date: fmtDate(date, locale) })}</span>;
}

function Detail({ report, error, reload, back }: Answer & { report?: TenantAvailability; back?: string }) {
  const { t, locale } = useI18n();
  const crumbs = (name: string) => back && <Breadcrumb items={[{ label: t("tenant.all"), to: back }, { label: name }]} />;
  if (!report) {
    return (
      <>
        {crumbs(t("common.tenant"))}
        {error ? <ErrorNote error={error} onRetry={reload} /> : <Loading />}
      </>
    );
  }
  const { tenant: x, devices, incidents, timezone } = report;
  const monitored = x.achieved !== null;
  return (
    <>
      {crumbs(x.name)}
      <ErrorNote error={error} onRetry={reload} />
      <Panel title={x.name} sub={x.data_from && t("rep.dataFrom", { date: fmtDate(x.data_from, locale) })}>
        <dl className="report-facts" aria-label={t("rep.summary")}>
          <div>
            <dt>{t("rep.achieved")}</dt>
            <dd>
              <Achieved value={x.achieved} target={x.target} />
            </dd>
          </div>
          <div>
            <dt>{t("rep.target")}</dt>
            <dd>{fmtTarget(x.target)}</dd>
          </div>
          <div>
            <dt>
              <OutageLabel />
            </dt>
            <dd>{outage(x, t)}</dd>
          </div>
        </dl>
        <DayLegend />
        <DayBars days={x.days} target={x.target} label={t("rep.days", { name: x.name })} />
        {!monitored && <p className="report-note">{t("rep.noData")}</p>}
      </Panel>

      {devices.length > 0 && (
        <Panel title={t("rep.perDevice")} flush>
          <table className="table">
            <thead>
              <tr>
                <th>{t("rep.device")}</th>
                <th>{t("rep.daily")}</th>
                <th className="r">{t("rep.achieved")}</th>
                <th className="r">{t("rep.down")}</th>
                <th className="r">{t("rep.unreach")}</th>
              </tr>
            </thead>
            <tbody>
              {devices.map((d) => (
                <tr key={d.device_id ?? `deleted-${d.hostname}`}>
                  <td>
                    {d.device_id === null ? (
                      <>
                        <span className="strong">{d.hostname}</span>
                        <span className="sub">{t("rep.deleted")}</span>
                      </>
                    ) : (
                      <Link to={`/devices/${d.device_id}`} className="strong">
                        {d.hostname}
                      </Link>
                    )}
                  </td>
                  <td className="report-bars">
                    <DayBars compact days={d.days} target={x.target} label={t("rep.days", { name: d.hostname })} />
                  </td>
                  <td className="r num">
                    <Achieved value={d.achieved} target={x.target} />
                  </td>
                  <td className="r num">{d.achieved === null ? "—" : fmtDuration(d.down_s, t)}</td>
                  <td className="r num">{d.achieved === null ? "—" : fmtDuration(d.unreach_s, t)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Panel>
      )}

      {monitored && (
        <Panel title={t("rep.incidents")} flush>
          {incidents.length === 0 ? (
            <p className="report-empty">{t("rep.noIncidents")}</p>
          ) : (
            <table className="table">
              <thead>
                <tr>
                  <th>{t("rep.device")}</th>
                  <th>{t("rep.status")}</th>
                  <th>{t("rep.reason")}</th>
                  <th>{t("rep.started")}</th>
                  <th>{t("rep.ended")}</th>
                  <th className="r">{t("rep.duration")}</th>
                </tr>
              </thead>
              <tbody>
                {incidents.map((i) => (
                  <tr key={`${i.hostname}-${i.started_at}-${i.status}`}>
                    <td className="strong">{i.hostname}</td>
                    <td>
                      <span className={`status st-${i.status}`}>
                        <Led status={i.status} />
                        {t(`status.${i.status}`)}
                      </span>
                    </td>
                    <td>{reasonLabel(i.reason, t)}</td>
                    <td>{fmtInstant(i.started_at, timezone, locale)}</td>
                    <td>{i.ended_at ? fmtInstant(i.ended_at, timezone, locale) : t("rep.ongoing")}</td>
                    <td className="r num">
                      {fmtDuration(i.duration_s, t)}
                      {i.clipped && <span className="sub report-clipped">{t("rep.clipped")}</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </Panel>
      )}
    </>
  );
}
