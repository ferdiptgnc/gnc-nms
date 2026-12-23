// Pure text and geometry for the capacity forecast, kept free of React and the
// DOM so it can be tested with node --test.
import type { Forecast, Forecasts } from "../api";
import type { Key } from "../i18n";
import { fmtTarget } from "./reportData.ts";

type T = (k: Key, vars?: Record<string, string | number>) => string;

/** A crossing this close counts down in days; a later one is named by its date. */
export const SOON_DAYS = 14;

/** The most items GET /forecasts returns in one answer. */
export const MAX_FORECASTS = 1000;

/** A full answer may have left later items out. */
export const isCapped = (items: unknown[]) => items.length >= MAX_FORECASTS;

/** A number with at most one decimal and a comma: 2 is "2", 2.14 is "2,1". */
const oneDecimal = (v: number) => v.toFixed(1).replace(/\.0$/, "").replace(".", ",");

/** Calendar days from today to the instant, both dates taken in timeZone. */
export function daysUntil(iso: string, today: Date, timeZone: string): number {
  // en-CA writes YYYY-MM-DD, which Date.parse reads as midnight UTC.
  const day = (d: Date) => Date.parse(d.toLocaleDateString("en-CA", { timeZone }));
  return Math.round((day(new Date(iso)) - day(today)) / 86_400_000);
}

export function forecastHeadline(f: Pick<Forecast, "kind" | "threshold" | "crosses_at">, today: Date, t: T, timeZone: string, locale = "id"): string {
  const threshold = fmtTarget(f.threshold);
  const full = f.kind === "pool";
  const days = daysUntil(f.crosses_at, today, timeZone);
  // A stored crossing can be reached, or passed, before a run replaces it.
  if (days === 0) return t(full ? "fc.fullToday" : "fc.atToday", { threshold });
  if (days === 1) return t(full ? "fc.fullIn1" : "fc.atIn1", { threshold, n: days });
  if (days > 0 && days <= SOON_DAYS) return t(full ? "fc.fullIn" : "fc.atIn", { threshold, n: days });
  const date = dayMonth(f.crosses_at, timeZone, locale);
  if (days < 0) return t(full ? "fc.fullPassed" : "fc.atPassed", { threshold, date });
  return t(full ? "fc.fullOn" : "fc.atOn", { threshold, date });
}

const tag = (locale: string) => (locale === "en" ? "en-GB" : "id-ID");

/** "8 Jan", in timeZone. */
const dayMonth = (iso: string, timeZone: string, locale: string) =>
  new Intl.DateTimeFormat(tag(locale), { timeZone, day: "numeric", month: "short" }).format(new Date(iso));

/**
 * What to say about the run behind an answer: when it was computed, a warning
 * once that is out of date, and the sentence that stands for a missing result.
 * "Nothing will cross" is claimed only for an empty, computed and fresh answer.
 */
export function forecastState(
  resp: Pick<Forecasts, "timezone" | "computed_at" | "stale"> & { items: unknown[] },
  now: Date,
  t: T,
  locale = "id",
): { note: string | null; warning: string | null; empty: string | null } {
  const { computed_at: at, timezone: timeZone } = resp;
  if (!at) return { note: null, warning: null, empty: t("fc.never") };
  const time = new Intl.DateTimeFormat(tag(locale), { timeZone, hour: "2-digit", minute: "2-digit", hour12: false }).format(new Date(at));
  const dated = `${dayMonth(at, timeZone, locale)} ${time}`;
  return {
    note: t("fc.computed", { time: daysUntil(at, now, timeZone) === 0 ? time : dated }),
    warning: resp.stale ? t("fc.stale", { time: dated }) : null,
    empty: !resp.stale && resp.items.length === 0 ? t("fc.empty") : null,
  };
}

export function forecastRate(f: Pick<Forecast, "slope_per_day">, t: T): string {
  return t("fc.rate", { rate: oneDecimal(f.slope_per_day * 7) });
}

/** The current value; rounding never lifts it onto the threshold from below. */
export function fmtCurrent(v: number, threshold: number): string {
  let shown = Number(v.toFixed(1));
  if (v < threshold && shown >= threshold) shown = threshold - 0.1;
  return `${oneDecimal(shown)}%`;
}

export function forecastTitle(f: Pick<Forecast, "kind" | "label" | "hostname">, t: T): string {
  return t(`fc.${f.kind}`, { name: f.kind === "memory" ? f.hostname : f.label });
}

/**
 * The dashed continuation as [day index, value] pairs: from the fitted value of
 * the last day to where the fitted line reaches the threshold.
 */
export function projection(points: (number | null)[], slope: number, intercept: number, threshold: number): [number, number][] {
  const last = points.length - 1;
  if (slope <= 0) return [];
  const cross = (threshold - intercept) / slope;
  if (cross <= last) return [];
  return [
    [last, intercept + slope * last],
    [cross, threshold],
  ];
}

/**
 * The SVG paths of a spark of size w×h. x spans day 0 to the crossing, y the
 * values drawn and the threshold. The line breaks at missing days; a day with no
 * neighbour is a dot (a zero-length segment, drawn with round caps).
 */
export function sparkModel(points: (number | null)[], slope: number, intercept: number, threshold: number, w: number, h: number) {
  const ahead = projection(points, slope, intercept, threshold);
  const values = [threshold, ...ahead.map((p) => p[1]), ...points.filter((v): v is number => v !== null)];
  const lo = Math.min(...values);
  const span = Math.max(...values) - lo || 1;
  const xMax = Math.max(points.length - 1, ...ahead.map((p) => p[0])) || 1;
  const pad = 2; // room for the stroke at the top and bottom
  const round = (v: number) => Math.round(v * 10) / 10;
  const x = (i: number) => round((i / xMax) * w);
  const y = (v: number) => round(pad + (1 - (v - lo) / span) * (h - 2 * pad));
  let line = "";
  let dots = "";
  points.forEach((v, i) => {
    if (v === null) return;
    const joined = (points[i - 1] ?? null) !== null;
    line += `${joined ? "L" : "M"}${x(i)} ${y(v)}`;
    if (!joined && (points[i + 1] ?? null) === null) dots += `M${x(i)} ${y(v)}h0`;
  });
  return {
    line,
    dots,
    projection: ahead.map(([i, v], n) => `${n ? "L" : "M"}${x(i)} ${y(v)}`).join(""),
    thresholdY: y(threshold),
  };
}
