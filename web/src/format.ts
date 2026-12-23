import type { Key } from "./i18n";

type T = (k: Key, v?: Record<string, string | number>) => string;

const wibDate = (locale: string) =>
  new Intl.DateTimeFormat(locale === "en" ? "en-GB" : "id-ID", {
    timeZone: "Asia/Jakarta", day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit", hour12: false,
  });

/** Date and time in WIB, e.g. "17 Des 10.42 WIB"; without the zone where a heading already says WIB. */
export function fmtTime(iso: string | null | undefined, locale: string, zone = true): string {
  if (!iso) return "—";
  const s = wibDate(locale).format(new Date(iso));
  return zone ? `${s} WIB` : s;
}

const wibDay = (d: Date) => d.toLocaleDateString("en-CA", { timeZone: "Asia/Jakarta" });

/** The WIB time of day for today, e.g. "10.21"; with the date for an earlier day. No zone. */
export function fmtClock(iso: string, locale: string): string {
  const d = new Date(iso);
  if (wibDay(d) !== wibDay(new Date())) return fmtTime(iso, locale, false);
  return d.toLocaleTimeString(locale === "en" ? "en-GB" : "id-ID", { timeZone: "Asia/Jakarta", hour: "2-digit", minute: "2-digit", hour12: false });
}

export function fmtDuration(seconds: number, t: T): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return t("dur.s", { n: s });
  const m = Math.floor(s / 60);
  if (m < 60) return t("dur.m", { n: m });
  const h = Math.floor(m / 60);
  if (h < 24) return t("dur.h", { n: h, m: m % 60 });
  return t("dur.d", { n: Math.floor(h / 24), h: h % 24 });
}

export function fmtAgo(iso: string | null | undefined, t: T): string {
  if (!iso) return t("common.never");
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 45) return t("time.justNow");
  return t("time.ago", { v: fmtDuration(s, t) });
}

export function since(iso: string, until?: string | null): number {
  return ((until ? new Date(until).getTime() : Date.now()) - new Date(iso).getTime()) / 1000;
}

/** Bits per second with SI units. */
export function fmtBps(v: number): string {
  if (!isFinite(v) || v <= 0) return "0 bps";
  const units = ["bps", "Kbps", "Mbps", "Gbps", "Tbps"];
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  return `${v >= 100 ? v.toFixed(0) : v >= 10 ? v.toFixed(1) : v.toFixed(2)} ${units[i]}`;
}

export function fmtSpeed(bps: number): string {
  return bps > 0 ? fmtBps(bps).replace(/\.0+ /, " ").replace(/(\.\d*?)0+ /, "$1 ").replace(/\. /, " ") : "—";
}

export function fmtNum(v: number, digits = 1): string {
  return Number.isInteger(v) ? String(v) : v.toFixed(digits);
}
