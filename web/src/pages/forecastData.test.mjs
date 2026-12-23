// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { id } from "../i18n/id.ts";
import { en } from "../i18n/en.ts";
import { daysUntil, fmtCurrent, forecastHeadline, forecastRate, forecastState, forecastTitle, isCapped, MAX_FORECASTS, projection, sparkModel } from "./forecastData.ts";

const tr = (dict) => (k, vars = {}) => (dict[k] ?? k).replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m));
const t = tr(id);
const zone = "Asia/Jakarta";
// 23 December, 10.00 in Jakarta.
const today = new Date("2026-12-23T03:00:00Z");
// Local midnight in Jakarta of the given date, as the API sends it.
const midnight = (date) => new Date(`${date}T00:00:00+07:00`).toISOString();
const item = (kind, date, threshold = 80) => ({ kind, threshold, crosses_at: midnight(date), label: "x", hostname: "h" });

test("a pool 4 days out is full in ±4 days", () => {
  assert.equal(forecastHeadline(item("pool", "2026-12-27", 100), today, t, zone), "Penuh ±4 hari");
});

test("a port 16 days out names the date in the response's zone", () => {
  const f = { kind: "port", threshold: 80, crosses_at: "2027-01-07T17:00:00Z" };
  assert.equal(daysUntil(f.crosses_at, today, zone), 16);
  assert.equal(forecastHeadline(f, today, t, zone), "80% pada 8 Jan");
});

test("14 days is still a countdown, 15 is a date", () => {
  assert.equal(forecastHeadline(item("memory", "2027-01-06", 90), today, t, zone), "90% ±14 hari");
  assert.equal(forecastHeadline(item("memory", "2027-01-07", 90), today, t, zone), "90% pada 7 Jan");
  assert.equal(forecastHeadline(item("pool", "2027-01-07", 100), today, t, zone), "Penuh pada 7 Jan");
});

test("days are counted on the zone's calendar, not in 24-hour steps", () => {
  // 23.30 in Jakarta: the next local midnight is half an hour away, one day on.
  const late = new Date("2026-12-23T16:30:00Z");
  assert.equal(daysUntil(midnight("2026-12-24"), late, zone), 1);
  // The same instants are both on 23 December in UTC.
  assert.equal(daysUntil(midnight("2026-12-24"), late, "UTC"), 0);
});

test("a crossing day that is today says so", () => {
  assert.equal(forecastHeadline(item("pool", "2026-12-23", 100), today, t, zone), "Penuh hari ini");
  assert.equal(forecastHeadline(item("port", "2026-12-23"), today, t, zone), "80% hari ini");
});

test("a crossing day already past names the date as passed", () => {
  assert.equal(forecastHeadline(item("pool", "2026-12-22", 100), today, t, zone), "Penuh pada 22 Des (terlewati)");
  assert.equal(forecastHeadline(item("memory", "2026-12-08", 90), today, t, zone), "90% pada 8 Des (terlewati)");
});

test("tomorrow is ±1 day", () => {
  assert.equal(forecastHeadline(item("pool", "2026-12-24", 100), today, t, zone), "Penuh ±1 hari");
});

test("today, passed and one day in English", () => {
  const h = (kind, date, threshold) => forecastHeadline(item(kind, date, threshold), today, tr(en), zone, "en");
  assert.equal(h("pool", "2026-12-23", 100), "Full today");
  assert.equal(h("port", "2026-12-23"), "80% today");
  assert.equal(h("pool", "2026-12-08", 100), "Full on 8 Dec (passed)");
  assert.equal(h("port", "2026-12-08"), "80% on 8 Dec (passed)");
  assert.equal(h("pool", "2026-12-24", 100), "Full in ±1 day");
  assert.equal(h("port", "2026-12-24"), "80% in ±1 day");
  assert.equal(h("pool", "2026-12-25", 100), "Full in ±2 days");
});

test("the threshold has a comma and no trailing zeros", () => {
  assert.equal(forecastHeadline(item("port", "2026-12-27", 85.5), today, t, zone), "85,5% ±4 hari");
});

test("the headline is English in the English dictionary", () => {
  assert.equal(forecastHeadline(item("port", "2027-01-08"), today, tr(en), zone, "en"), "80% on 8 Jan");
});

test("forecastRate is the weekly rise with one decimal and a comma", () => {
  assert.equal(forecastRate({ slope_per_day: 0.3 }, t), "naik 2,1% per minggu");
});

test("forecastRate drops a zero decimal", () => {
  assert.equal(forecastRate({ slope_per_day: 2 / 7 }, t), "naik 2% per minggu");
  assert.equal(forecastRate({ slope_per_day: 10 / 7 }, t), "naik 10% per minggu");
});

test("fmtCurrent never rounds a value onto its threshold", () => {
  assert.equal(fmtCurrent(58, 80), "58%");
  assert.equal(fmtCurrent(57.94, 80), "57,9%");
  assert.equal(fmtCurrent(79.97, 80), "79,9%");
});

test("forecastTitle names the pool, the port or the device", () => {
  assert.equal(forecastTitle({ kind: "pool", label: "pool-tamu", hostname: "h" }, t), "Pool DHCP pool-tamu");
  assert.equal(forecastTitle({ kind: "port", label: "ether1", hostname: "h" }, t), "Port ether1");
  assert.equal(forecastTitle({ kind: "memory", label: "", hostname: "core-01" }, t), "Memori core-01");
});

test("projection runs from the last day to the threshold", () => {
  const points = Array.from({ length: 30 }, (_, i) => 40 + i);
  const line = projection(points, 1, 40, 80);
  assert.deepEqual(line[0], [29, 69]);
  assert.deepEqual(line.at(-1), [40, 80]);
});

test("projection starts on the fitted value even when today is missing", () => {
  const points = Array.from({ length: 30 }, (_, i) => (i === 29 ? null : 40));
  const line = projection(points, 0.7, 40, 90);
  assert.equal(line[0][0], 29);
  assert.equal(line[0][1], 40 + 0.7 * 29);
  assert.equal(line.at(-1)[1], 90);
});

test("there is no projection for a line that never reaches the threshold", () => {
  assert.deepEqual(projection([1, 2], 0, 1, 80), []);
  assert.deepEqual(projection([90, 91], 1, 90, 80), []);
});

test("sparkModel breaks the line at missing days and fits the crossing", () => {
  const points = Array.from({ length: 30 }, (_, i) => (i === 10 ? null : 40 + i));
  const m = sparkModel(points, 1, 40, 80, 120, 36);
  assert.equal(m.line.match(/M/g).length, 2);
  assert.ok(m.projection.endsWith(`L120 ${m.thresholdY}`), m.projection);
  assert.ok(m.thresholdY >= 0 && m.thresholdY < 36);
});

test("sparkModel marks a day with no neighbours with a dot", () => {
  const points = Array.from({ length: 30 }, (_, i) => (i === 5 || i > 20 ? 50 : null));
  assert.equal(sparkModel(points, 1, 30, 80, 120, 36).dots.match(/M/g).length, 1);
});

test("a full answer from the API is reported as capped", () => {
  assert.equal(MAX_FORECASTS, 1000);
  assert.equal(isCapped(Array.from({ length: 999 })), false);
  assert.equal(isCapped(Array.from({ length: 1000 })), true);
  assert.equal(t("fc.capped", { n: MAX_FORECASTS }), "Menampilkan 1000 item pertama.");
});

// The API's answer: computed at 08.05 in Jakarta today, unless overridden.
const resp = (over = {}) => ({ timezone: zone, computed_at: "2026-12-23T08:05:00+07:00", stale: false, items: [{}], ...over });
const state = (over) => forecastState(resp(over), today, t);

test("fresh forecasts carry only the time they were computed", () => {
  assert.deepEqual(state(), { note: "dihitung 08.05", warning: null, empty: null });
});

test("an empty fresh answer is the all-clear", () => {
  assert.deepEqual(state({ items: [] }), {
    note: "dihitung 08.05", warning: null, empty: "Tidak ada yang diperkirakan melewati ambang dalam 90 hari.",
  });
});

test("another day in the response's zone adds the date", () => {
  // 23.50 on the 22nd in Jakarta, although UTC calls it the 22nd at 16.50.
  assert.equal(state({ computed_at: "2026-12-22T16:50:00Z" }).note, "dihitung 22 Des 23.50");
  // 00.10 on the 23rd in Jakarta is still the 22nd in UTC.
  assert.equal(state({ computed_at: "2026-12-22T17:10:00Z" }).note, "dihitung 00.10");
});

test("stale forecasts warn with the date and keep quiet about the all-clear", () => {
  const warning = "Prediksi belum diperbarui sejak 23 Des 08.05.";
  assert.deepEqual(state({ stale: true }), { note: "dihitung 08.05", warning, empty: null });
  assert.deepEqual(state({ stale: true, items: [] }), { note: "dihitung 08.05", warning, empty: null });
});

test("never computed is said instead of the all-clear, with or without rows", () => {
  const never = { note: null, warning: null, empty: "Prediksi belum dihitung." };
  assert.deepEqual(state({ computed_at: null, stale: true }), never);
  assert.deepEqual(state({ computed_at: null, stale: true, items: [] }), never);
});

test("the run state is English in the English dictionary", () => {
  const at = (over) => forecastState(resp(over), today, tr(en), "en");
  assert.equal(at({ stale: true }).warning, "Forecasts not updated since 23 Dec 08:05.");
  assert.equal(at().note, "computed 08:05");
  assert.equal(at({ computed_at: null }).empty, "Forecasts have not been computed yet.");
});
