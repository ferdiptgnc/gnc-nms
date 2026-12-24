// Time-series chart on uPlot: drag across the plot to zoom, double-click to
// reset. Times are shown in WIB (Asia/Jakarta) whatever the browser zone.
// Device charts also draw marks (chartMarks.ts); the legend is our own, so
// that it shows the latest values while the pointer is elsewhere.
import { useEffect, useRef, useState } from "react";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";
import { api, qs, type Series } from "../api";
import { useI18n, type Key } from "../i18n";
import { fmtBps, fmtClock, fmtNum } from "../format";
import { colors, ledColors, seriesColors, statusBgColors, statusColors } from "../theme";
import { align, legendLabel } from "./chartData";
import { yRange, type Marks } from "./chartMarks";

export type RangeKey = "1h" | "6h" | "24h" | "7d" | "30d";
export const RANGES: RangeKey[] = ["1h", "6h", "24h", "7d", "30d"];

type Fmt = (v: number) => string;
export const kindFormat: Record<string, Fmt> = {
  traffic: fmtBps,
  errors: (v) => `${fmtNum(v)}/mnt`,
  cpu: (v) => `${fmtNum(v)}%`,
  memory: (v) => `${fmtNum(v)}%`,
  temperature: (v) => `${fmtNum(v)} °C`,
  voltage: (v) => `${fmtNum(v, 2)} V`,
  sessions: (v) => fmtNum(v, 0),
  rtt: (v) => `${fmtNum(v)} ms`,
  loss: (v) => `${fmtNum(v)}%`,
  poll: (v) => `${fmtNum(v, 0)} ms`,
};

/** metricFormat formats a value of a built-in kind, or of a poller field with its unit. */
export function metricFormat(kind: string, unit?: string): Fmt {
  if (unit !== undefined) return (v) => (unit ? `${fmtNum(v)} ${unit}` : fmtNum(v));
  return kindFormat[kind] ?? ((v: number) => fmtNum(v));
}

export const SPAN: Record<RangeKey, number> = { "1h": 3600, "6h": 6 * 3600, "24h": 86400, "7d": 7 * 86400, "30d": 30 * 86400 };

const ID_NAMES = {
  MMMM: ["Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"],
  MMM: ["Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"],
  WWWW: ["Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"],
  WWW: ["Min", "Sen", "Sel", "Rab", "Kam", "Jum", "Sab"],
};

/** wibFormat formats axis ticks in WIB: clock time for short spans, day and month for long ones. */
function wibFormat(locale: string, long: boolean) {
  const f = new Intl.DateTimeFormat(locale === "en" ? "en-GB" : "id-ID", {
    timeZone: "Asia/Jakarta",
    hour12: false,
    ...(long ? { day: "numeric", month: "short" } : { hour: "2-digit", minute: "2-digit" }),
  });
  return (ts: number) => f.format(new Date(ts * 1000));
}

/** Chart draws one graph; params (from metricItems) replace kind and ifIndex as the query, and unit formats poller values. */
export function Chart({ deviceId, kind, range, ifIndex, title, height = 200, params, unit, legend, mark }: {
  deviceId: number; kind: string; range: RangeKey; ifIndex?: number; title?: string; height?: number; params?: Record<string, string>; unit?: string;
  /** Names a lone series whose own label means nothing (MetricItem.series). */
  legend?: string;
  /** The marks to draw over a window of from..to seconds. */
  mark?: (from: number, to: number) => Marks;
}) {
  const { t, locale } = useI18n();
  const box = useRef<HTMLDivElement>(null);
  const loadedAt = useRef(0);
  const plot = useRef<uPlot | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "empty" | "failed">("loading");
  const [series, setSeries] = useState<Series[]>([]);

  // The sample under the pointer, or null while it is elsewhere.
  const [at, setAt] = useState<number | null>(null);
  const columns = useRef<uPlot.AlignedData | null>(null);
  // The threshold is above what the y axis shows.
  const [offScale, setOffScale] = useState(false);
  const marksNow = state === "ok" && mark ? mark(loadedAt.current - SPAN[range], loadedAt.current) : undefined;
  const drawn = useRef<Marks | undefined>(undefined);
  drawn.current = marksNow;
  const marksKey = JSON.stringify(marksNow);
  const threshold = marksNow?.threshold?.value;
  const marked = !!mark;

  const query = params ? qs({ ...params, range }) : qs({ kind, range, ifindex: ifIndex });

  useEffect(() => {
    let live = true;
    setState("loading");
    api
      .get<Series[]>(`/devices/${deviceId}/graph${query}`)
      .then((s) => {
        if (!live) return;
        loadedAt.current = Math.floor(Date.now() / 1000);
        setSeries(s);
        setState(s.some((x) => x.points.length > 0) ? "ok" : "empty");
      })
      .catch(() => live && setState("failed"));
    return () => {
      live = false;
    };
  }, [deviceId, query]);

  useEffect(() => {
    const el = box.current;
    if (!el || state !== "ok") return;
    const fmt = metricFormat(kind, unit);
    const opts: uPlot.Options = {
      width: el.clientWidth || 600,
      height,
      tzDate: (ts) => uPlot.tzDate(new Date(ts * 1e3), "Asia/Jakarta"),
      ...(locale === "id" ? { fmtDate: (tpl: string) => uPlot.fmtDate(tpl, ID_NAMES) } : {}),
      cursor: { drag: { x: true, y: false, setScale: true } },
      scales: { y: { range: (_u, min, max) => yRange(min, max, threshold) } },
      legend: { show: false },
      // Room above the plot for the labels of the event lines.
      padding: [marked ? 22 : null, null, null, null],
      hooks: {
        drawClear: [(u) => drawBands(u, drawn.current)],
        draw: [(u) => drawLines(u, drawn.current)],
        setCursor: [(u) => setAt(u.cursor.idx ?? null)],
        // Zooming changes the y axis, so this is asked after every rescale.
        setScale: [(u, key) => key === "y" && setOffScale(threshold !== undefined && threshold > (u.scales.y.max ?? 0))],
      },
      axes: [
        {
          stroke: colors.muted,
          grid: { stroke: colors.line, width: 1 },
          ticks: { stroke: colors.line },
          values: (u, splits) => {
            const long = (u.scales.x.max ?? 0) - (u.scales.x.min ?? 0) > 2 * 86400;
            const f = wibFormat(locale, long);
            return splits.map((v) => (v == null ? "" : f(v)));
          },
        },
        {
          stroke: colors.muted,
          grid: { stroke: colors.line, width: 1 },
          ticks: { show: false },
          size: 72,
          values: (_u, vals) => vals.map((v) => (v == null ? "" : fmt(v))),
        },
      ],
      series: [
        {},
        ...series.map((_s, i) => ({
          stroke: seriesColors[i % seriesColors.length],
          width: 1.5,
          fill: series.length <= 2 ? seriesColors[i % seriesColors.length] + "14" : undefined,
        })),
      ],
    };
    const to = loadedAt.current;
    columns.current = align(series, to - SPAN[range], to) as uPlot.AlignedData;
    setAt(null);
    plot.current = new uPlot(opts, columns.current, el);
    const ro = new ResizeObserver(() => plot.current?.setSize({ width: el.clientWidth, height }));
    ro.observe(el);
    return () => {
      ro.disconnect();
      plot.current?.destroy();
      plot.current = null;
    };
  }, [series, state, kind, unit, height, t, locale, range, threshold, marked]);

  // Marks that arrive or change later are redrawn without losing the zoom.
  useEffect(() => {
    plot.current?.redraw(false);
  }, [marksKey]);

  const fmt = metricFormat(kind, unit);
  const when = at !== null ? columns.current?.[0][at] : undefined;
  return (
    <figure className="chart">
      {title && <figcaption>{title}</figcaption>}
      {state === "ok" ? (
        <>
          <ul className="chart-legend">
            {series.map((s, i) => {
              const v = at !== null ? columns.current?.[i + 1]?.[at] : s.points[s.points.length - 1]?.[1];
              return (
                <li key={i}>
                  <span className="chart-key" style={{ background: seriesColors[i % seriesColors.length] }} />
                  {legendLabel(kind, s.label, legend, (k) => t(k as Key))}
                  <strong className="num">{v == null ? "—" : fmt(v)}</strong>
                </li>
              );
            })}
            {!!marksNow?.bands.length && (
              <li>
                <span className="chart-key chart-key-band" />
                {t("chart.alertBand")}
              </li>
            )}
            {offScale && marksNow?.threshold && <li>{t("chart.thresholdOff", { label: marksNow.threshold.label })}</li>}
            {/* Always present, so that the plot below does not move when the pointer enters it. */}
            <li className={`chart-when num${when === undefined ? " chart-when-idle" : ""}`} aria-hidden={when === undefined}>
              {when !== undefined ? `${fmtClock(new Date(when * 1000).toISOString(), locale)} WIB` : "\u00a0"}
            </li>
          </ul>
          <div ref={box} className="chart-plot" />
          {marksNow && <MarkText marks={marksNow} />}
        </>
      ) : (
        <div className="chart-empty" style={{ height }}>
          {state === "loading" ? t("common.loading") : state === "empty" ? t("chart.noData") : t("chart.failed")}
        </div>
      )}
    </figure>
  );
}

/** The marks in words: the canvas is silent to a screen reader. */
function MarkText({ marks }: { marks: Marks }) {
  const { t, locale } = useI18n();
  const clock = (ts: number) => fmtClock(new Date(ts * 1000).toISOString(), locale);
  const words = [
    ...(marks.threshold ? [marks.threshold.label] : []),
    ...marks.lines.map((l) => `${l.label} ${clock(l.ts)}`),
    ...marks.bands.map((b) => `${t("chart.alertBand")} ${clock(b.from)} – ${clock(b.to)}`),
  ];
  return words.length ? (
    <p className="sr-only">
      {t("chart.marks")}: {words.join("; ")}
    </p>
  ) : null;
}

/** Bands sit behind the grid and the series. */
function drawBands(u: uPlot, marks: Marks | undefined) {
  if (!marks) return;
  const { left, top, width, height } = u.bbox;
  u.ctx.save();
  u.ctx.fillStyle = statusBgColors.down;
  for (const b of marks.bands) {
    const x0 = Math.max(left, u.valToPos(b.from, "x", true));
    const x1 = Math.min(left + width, u.valToPos(b.to, "x", true));
    // At least 3px, so that a short alert is still seen.
    if (x1 >= left && x0 <= left + width) u.ctx.fillRect(x0, top, Math.max(3 * uPlot.pxRatio, x1 - x0), height);
  }
  u.ctx.restore();
}

function drawLines(u: uPlot, marks: Marks | undefined) {
  if (!marks) return;
  const { ctx } = u;
  const px = uPlot.pxRatio;
  const { left, top, width, height } = u.bbox;
  const line = (x0: number, y0: number, x1: number, y1: number, color: string) => {
    ctx.strokeStyle = color;
    ctx.beginPath();
    ctx.moveTo(x0, y0);
    ctx.lineTo(x1, y1);
    ctx.stroke();
  };
  ctx.save();
  ctx.lineWidth = px;
  ctx.setLineDash([5 * px, 4 * px]);
  ctx.font = `${12 * px}px "IBM Plex Sans", sans-serif`;
  const th = marks.threshold;
  if (th) {
    const y = u.valToPos(th.value, "y", true);
    if (y >= top && y <= top + height) {
      line(left, y, left + width, y, ledColors.down);
      ctx.fillStyle = statusColors.down;
      ctx.textAlign = "left";
      ctx.textBaseline = "bottom";
      ctx.fillText(th.label, left + 6 * px, y - 3 * px);
    }
  }
  ctx.textAlign = "center";
  ctx.textBaseline = "bottom";
  // A label that would cover the one before it is left out; its line stays.
  let labelled = -Infinity;
  for (const l of marks.lines) {
    const x = u.valToPos(l.ts, "x", true);
    if (x < left || x > left + width) continue;
    line(x, top, x, top + height, colors.muted);
    const half = ctx.measureText(l.label).width / 2;
    const mid = Math.min(Math.max(x, left + half), left + width - half);
    if (mid - half < labelled + 8 * px) continue;
    ctx.fillStyle = colors.ink2;
    ctx.fillText(l.label, mid, top - 4 * px);
    labelled = mid + half;
  }
  ctx.restore();
}

export function RangePicker({ value, onChange }: { value: RangeKey; onChange: (r: RangeKey) => void }) {
  const { t } = useI18n();
  return (
    <div className="seg" role="group" aria-label={t("col.time")}>
      {RANGES.map((r) => (
        <button key={r} type="button" aria-pressed={value === r} className={value === r ? "on" : ""} onClick={() => onChange(r)}>
          {t(`range.${r}` as Key)}
        </button>
      ))}
    </div>
  );
}
