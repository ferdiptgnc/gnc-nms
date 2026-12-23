// Pure formatting for the availability reports, kept free of React and the DOM
// so it can be tested with node --test.
import type { Day } from "../api";
import { fmtDuration } from "../format.ts";
import type { Key } from "../i18n";

type T = (k: Key, vars?: Record<string, string | number>) => string;

const intlLocale = (locale: string) => (locale === "en" ? "en-GB" : "id-ID");

/** monthOptions lists the last n months up to now in tz, newest first: this one and the 24 the API serves. */
export function monthOptions(now: Date, tz = "Asia/Jakarta", n = 25, locale = "id"): { value: string; label: string }[] {
  const [year, month] = now.toLocaleDateString("en-CA", { timeZone: tz }).split("-").map(Number);
  const label = new Intl.DateTimeFormat(intlLocale(locale), { timeZone: "UTC", month: "long", year: "numeric" });
  return Array.from({ length: n }, (_, i) => {
    const d = new Date(Date.UTC(year, month - 1 - i, 1));
    return { value: d.toISOString().slice(0, 7), label: label.format(d) };
  });
}

/** The month's name alone, from "YYYY-MM". */
export function monthName(month: string, locale: string): string {
  return new Intl.DateTimeFormat(intlLocale(locale), { timeZone: "UTC", month: "long" }).format(new Date(`${month}-01`));
}

/** fmtDate writes a report's "YYYY-MM-DD", already a date in the report's timezone. */
export function fmtDate(date: string, locale: string): string {
  return new Intl.DateTimeFormat(intlLocale(locale), { timeZone: "UTC", day: "numeric", month: "long", year: "numeric" }).format(new Date(date));
}

/** fmtInstant writes a date and time in the report's timezone, e.g. "17 Des, 17.48 WIB". */
export function fmtInstant(iso: string, timeZone: string, locale: string): string {
  const d = new Date(iso);
  const time = new Intl.DateTimeFormat(intlLocale(locale), { timeZone, day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit", hour12: false });
  // Only the Indonesian locale names the Indonesian zones (WIB, WITA, WIT).
  const zone = new Intl.DateTimeFormat("id-ID", { timeZone, timeZoneName: "short" }).formatToParts(d).find((p) => p.type === "timeZoneName");
  return `${time.format(d)} ${zone?.value ?? ""}`.trim();
}

/**
 * An availability figure; "—" where nothing was monitored. Rounding never lifts
 * it onto 100 or onto ceil (the target it is judged against) from below.
 */
export function fmtPct(v: number | null, ceil = 100): string {
  if (v === null) return "—";
  let shown = Number(v.toFixed(2));
  for (const limit of [100, ceil]) if (v < limit && shown >= limit) shown = limit - 0.01;
  return `${shown.toFixed(2).replace(".", ",")}%`;
}

/** A target as it was set: 99.5 is "99,5%", 100 is "100%". */
export function fmtTarget(v: number): string {
  return `${v.toFixed(3).replace(/\.?0+$/, "").replace(".", ",")}%`;
}

export function dayClass(state: string): Day["state"] {
  return state === "ok" || state === "minor" || state === "breach" ? state : "none";
}

/**
 * dayLabel is what one day's bar says in its tooltip and to a screen reader.
 * target is what the bar's colour was judged against.
 */
export function dayLabel(day: Day, t: T, locale: string, target?: number): string {
  const date = fmtDate(day.date, locale);
  if (day.pct === null) return t("rep.dayNone", { date });
  return t("rep.day", { date, pct: fmtPct(day.pct, target), down: fmtDuration(day.down, t), unreach: fmtDuration(day.unreach, t) });
}

/** The translated status reason of an incident, the code itself if unknown. */
export function reasonLabel(code: string, t: T): string {
  if (!code) return "—";
  const key = `reason.${code}`;
  const text = t(key as Key);
  return text === key ? code : text;
}
