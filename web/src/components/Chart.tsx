// Time-series chart on uPlot: drag across the plot to zoom, double-click to
// reset. Times are shown in WIB (Asia/Jakarta) whatever the browser zone.
import { useEffect, useRef, useState } from "react";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";
import { api, qs, type Series } from "../api";
import { useI18n, type Key } from "../i18n";
import { fmtBps, fmtNum } from "../format";
import { colors } from "../theme";

export type RangeKey = "1h" | "6h" | "24h" | "7d" | "30d";
export const RANGES: RangeKey[] = ["1h", "6h", "24h", "7d", "30d"];

const palette = [colors.accent, colors.navy, "#BF8700", "#8250DF", "#0969DA", "#CF222E", "#1A7F37", "#6E7781"];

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

const SPAN: Record<RangeKey, number> = { "1h": 3600, "6h": 6 * 3600, "24h": 86400, "7d": 7 * 86400, "30d": 30 * 86400 };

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

/**
 * align merges series that may have different timestamps into uPlot
 * columns. With a window [from, to] it pads both ends with empty points so
 * the x axis always spans the requested range, even with one sample.
 */
export function align(series: Series[], from?: number, to?: number): uPlot.AlignedData {
  const ts = new Set(series.flatMap((s) => s.points.map((p) => p[0])));
  if (from !== undefined && to !== undefined) {
    ts.add(from);
    ts.add(to);
  }
  const xs = Array.from(ts).sort((a, b) => a - b);
  const index = new Map(xs.map((x, i) => [x, i]));
  const cols = series.map((s) => {
    const col: (number | null)[] = new Array(xs.length).fill(null);
    for (const [x, y] of s.points) col[index.get(x)!] = y;
    return col;
  });
  return [xs, ...cols] as uPlot.AlignedData;
}

export function Chart({ deviceId, kind, range, ifIndex, title, height = 200 }: { deviceId: number; kind: string; range: RangeKey; ifIndex?: number; title?: string; height?: number }) {
  const { t, locale } = useI18n();
  const box = useRef<HTMLDivElement>(null);
  const loadedAt = useRef(0);
  const plot = useRef<uPlot | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "empty" | "failed">("loading");
  const [series, setSeries] = useState<Series[]>([]);

  useEffect(() => {
    let live = true;
    setState("loading");
    api
      .get<Series[]>(`/devices/${deviceId}/graph${qs({ kind, range, ifindex: ifIndex })}`)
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
  }, [deviceId, kind, range, ifIndex]);

  useEffect(() => {
    const el = box.current;
    if (!el || state !== "ok") return;
    const fmt = kindFormat[kind] ?? ((v: number) => fmtNum(v));
    const label = (l: string) => {
      const k = `chart.${l}` as Key;
      const s = t(k);
      return s === k ? l : s;
    };
    const opts: uPlot.Options = {
      width: el.clientWidth || 600,
      height,
      tzDate: (ts) => uPlot.tzDate(new Date(ts * 1e3), "Asia/Jakarta"),
      ...(locale === "id" ? { fmtDate: (tpl: string) => uPlot.fmtDate(tpl, ID_NAMES) } : {}),
      cursor: { drag: { x: true, y: false, setScale: true } },
      scales: { y: { range: (_u, min, max) => [Math.min(0, min), max > 0 ? max * 1.1 : 1] } },
      legend: { live: true },
      axes: [
        {
          stroke: colors.muted,
          grid: { stroke: colors.rule, width: 1 },
          ticks: { stroke: colors.rule },
          values: (u, splits) => {
            const long = (u.scales.x.max ?? 0) - (u.scales.x.min ?? 0) > 2 * 86400;
            const f = wibFormat(locale, long);
            return splits.map((v) => (v == null ? "" : f(v)));
          },
        },
        {
          stroke: colors.muted,
          grid: { stroke: colors.rule, width: 1 },
          ticks: { show: false },
          size: 72,
          values: (_u, vals) => vals.map((v) => (v == null ? "" : fmt(v))),
        },
      ],
      series: [
        {
          label: t("col.time"),
          value: (_u: uPlot, v: number | null) => {
            if (v == null) return "—";
            return new Intl.DateTimeFormat(locale === "en" ? "en-GB" : "id-ID", {
              timeZone: "Asia/Jakarta", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hour12: false,
            }).format(new Date(v * 1000)) + " WIB";
          },
        },
        ...series.map((s, i) => ({
          label: label(s.label),
          stroke: palette[i % palette.length],
          width: 1.5,
          fill: series.length <= 2 ? palette[i % palette.length] + "1F" : undefined,
          value: (_u: uPlot, v: number | null) => (v == null ? "—" : fmt(v)),
        })),
      ],
    };
    const to = loadedAt.current;
    plot.current = new uPlot(opts, align(series, to - SPAN[range], to), el);
    const ro = new ResizeObserver(() => plot.current?.setSize({ width: el.clientWidth, height }));
    ro.observe(el);
    return () => {
      ro.disconnect();
      plot.current?.destroy();
      plot.current = null;
    };
  }, [series, state, kind, height, t, locale, range]);

  return (
    <figure className="chart">
      {title && <figcaption>{title}</figcaption>}
      {state === "ok" ? (
        <div ref={box} className="chart-plot" />
      ) : (
        <div className="chart-empty" style={{ height }}>
          {state === "loading" ? t("common.loading") : state === "empty" ? t("chart.noData") : t("chart.failed")}
        </div>
      )}
    </figure>
  );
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
