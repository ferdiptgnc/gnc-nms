// Pure helpers for the client lists: filtering and the time texts. Kept free
// of React so node --test can run them.
import type { Client, ClientPool, ClientSource, ClientSourceState } from "../api";
import type { Key } from "../i18n/id";

type T = (k: Key, v?: Record<string, string | number>) => string;

export const SOURCES: ClientSource[] = ["dhcp", "hotspot", "wireless", "capsman"];

/** Data older than this is called old: three collections (5 min apart) have not refreshed it. */
export const STALE_MS = 15 * 60 * 1000;

/** The server search's rule (store.Clients.Search): part of the name, the start of the IP, or part of the MAC in any notation. */
export function matchesClient(c: Client, q: string): boolean {
  const text = q.trim();
  if (!text) return true;
  const hex = text.replace(/[:.-]/g, "").toLowerCase();
  const mac = /^[0-9a-f]+$/.test(hex) && c.mac.replace(/:/g, "").includes(hex);
  return mac || c.ip.startsWith(text) || c.name.toLowerCase().includes(text.toLowerCase());
}

export function filterClients(list: Client[], f: { q: string; source: ClientSource | ""; showGone: boolean }): Client[] {
  return list.filter((c) => (f.showGone || c.connected) && (!f.source || c.source === f.source) && matchesClient(c, f.q));
}

export function sourceCounts(list: Client[], showGone: boolean): Record<"all" | ClientSource, number> {
  const n = { all: 0, dhcp: 0, hotspot: 0, wireless: 0, capsman: 0 };
  for (const c of list) {
    if (!showGone && !c.connected) continue;
    n.all++;
    n[c.source]++;
  }
  return n;
}

export function durationText(seconds: number, t: T): string {
  const m = Math.floor(seconds / 60);
  if (m < 1) return t("cl.dur.lt");
  if (m < 60) return t("cl.dur.m", { m });
  const h = Math.floor(m / 60);
  if (h < 24) return t("cl.dur.hm", { h, m: String(m % 60).padStart(2, "0") });
  return t("cl.dur.dh", { d: Math.floor(h / 24), h: h % 24 });
}

// Times are shown in WIB, as fmtTime does, whatever the browser's time zone.
const format = (d: Date, locale: string, options: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat(locale === "en" ? "en-GB" : "id-ID", { timeZone: "Asia/Jakarta", ...options }).format(d);
const clock = (d: Date, locale: string) => format(d, locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
const dayAndClock = (d: Date, locale: string) => `${format(d, locale, { day: "2-digit", month: "short" })} ${clock(d, locale)}`;
/** Whether two instants fall on the same WIB calendar day. */
const sameDay = (a: Date, b: Date) => {
  const day = (d: Date) => format(d, "en", { year: "numeric", month: "2-digit", day: "2-digit" });
  return day(a) === day(b);
};

/**
 * The time left on a lease, or when it ran out. A client that left before
 * its lease ran out shows none: the lease end says nothing about it.
 */
export function expiryText(c: Client, now: Date, t: T, locale: string): string {
  if (!c.expires_at) return "—";
  const end = new Date(c.expires_at);
  const left = (end.getTime() - now.getTime()) / 1000;
  if (left > 0) return c.connected ? t("cl.lease", { d: durationText(left, t) }) : "—";
  return t("cl.ended", { at: sameDay(end, now) ? clock(end, locale) : dayAndClock(end, locale) });
}

/** A row's status: connected, connected by data that is old (nothing refreshed it), or gone. */
export function clientState(c: Pick<Client, "connected" | "last_seen">, now: Date): "on" | "old" | "off" {
  if (!c.connected) return "off";
  return now.getTime() - new Date(c.last_seen).getTime() > STALE_MS ? "old" : "on";
}

export function seenText(iso: string, now: Date, t: T, locale: string): string {
  const seen = new Date(iso);
  if (now.getTime() - seen.getTime() < 10 * 60_000) return t("cl.now");
  if (sameDay(seen, now)) return t("cl.today", { at: clock(seen, locale) });
  const yesterday = new Date(now.getTime() - 24 * 3600_000); // WIB has no daylight saving
  if (sameDay(seen, yesterday)) return t("cl.yesterday", { at: clock(seen, locale) });
  return dayAndClock(seen, locale);
}

/**
 * The request of a search across devices. A plain string, so the page sends
 * exactly what was submitted. (api.ts's qs is not used: node --test cannot
 * load api.ts.)
 */
export function searchPath(f: { q: string; source: ClientSource | ""; showGone: boolean; tenant?: number }): string {
  const u = new URLSearchParams();
  const q = f.q.trim();
  if (q) u.set("q", q);
  if (f.source) u.set("source", f.source);
  if (!f.showGone) u.set("connected", "true");
  if (f.tenant) u.set("tenant", String(f.tenant));
  const s = u.toString();
  return s ? `/clients?${s}` : "/clients";
}

/**
 * The warning for a source whose last fetch failed, or whose data has not
 * been refreshed for STALE_MS (the credential was removed, the device
 * disabled or unreachable: nothing fails then), else null.
 */
export function staleNote(s: ClientSourceState, t: T, locale: string, now = new Date()): string | null {
  const source = t(`cl.src.${s.source}`);
  if (s.last_error && !s.last_ok_at) return t("cl.never", { source, error: s.last_error });
  if (!s.last_ok_at) return null;
  const ok = new Date(s.last_ok_at);
  // The date is left out for data from today.
  const at = sameDay(ok, now) ? clock(ok, locale) : dayAndClock(ok, locale);
  if (s.last_error) return t("cl.stale", { source, at, error: s.last_error });
  return now.getTime() - ok.getTime() > STALE_MS ? t("cl.idle", { source, at }) : null;
}

/** What a pool row shows. The share has one decimal and a point, as in the pool alert; it is hot from 90%. */
export function poolView(p: ClientPool, t: T): { use: string; percent: string; width: number; hot: boolean } {
  const shown = Math.round(p.percent * 10) / 10;
  return { use: t("cl.poolUse", { used: p.used, size: p.size }), percent: `${shown.toFixed(1)}%`, width: Math.min(100, shown), hot: shown >= 90 };
}
