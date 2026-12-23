// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { id } from "../i18n/id.ts";
import { dayClass, dayLabel, fmtDate, fmtInstant, fmtPct, fmtTarget, monthOptions, reasonLabel } from "./reportData.ts";

const t = (k, vars = {}) => (id[k] ?? k).replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m));

test("monthOptions lists this month and 24 before it, newest first", () => {
  const months = monthOptions(new Date("2026-12-23T05:00:00Z"));
  assert.equal(months.length, 25);
  assert.deepEqual(months[0], { value: "2026-12", label: "Desember 2026" });
  assert.equal(months[24].value, "2024-12");
});

test("monthOptions takes the current month in the given timezone", () => {
  // 31 December 17.30 UTC is already January in Jakarta.
  const now = new Date("2026-12-31T17:30:00Z");
  assert.equal(monthOptions(now)[0].value, "2027-01");
  assert.equal(monthOptions(now, "UTC")[0].value, "2026-12");
});

test("fmtPct has two decimals with a comma, and a dash for no value", () => {
  assert.equal(fmtPct(100), "100,00%");
  assert.equal(fmtPct(99.956), "99,96%");
  assert.equal(fmtPct(0), "0,00%");
  assert.equal(fmtPct(null), "—");
});

test("fmtTarget trims trailing zeros", () => {
  assert.equal(fmtTarget(99.5), "99,5%");
  assert.equal(fmtTarget(99.9), "99,9%");
  assert.equal(fmtTarget(100), "100%");
  assert.equal(fmtTarget(90), "90%");
  assert.equal(fmtTarget(99.999), "99,999%");
});

test("dayClass keeps the server's state and treats anything else as no data", () => {
  assert.equal(dayClass("breach"), "breach");
  assert.equal(dayClass("minor"), "minor");
  assert.equal(dayClass("ok"), "ok");
  assert.equal(dayClass("other"), "none");
});

test("fmtDate writes the calendar date of the report", () => {
  assert.equal(fmtDate("2026-12-03", "id"), "3 Desember 2026");
  assert.equal(fmtDate("2026-12-03", "en"), "3 December 2026");
});

test("dayLabel says the date, percentage and outage times", () => {
  const day = { date: "2026-12-03", up: 86100, down: 300, unreach: 0, pct: 99.65277, state: "minor" };
  assert.equal(dayLabel(day, t, "id"), `3 Desember 2026: 99,65%. Down ${t("dur.m", { n: 5 })}, tak terjangkau ${t("dur.s", { n: 0 })}.`);
  assert.equal(dayLabel({ ...day, pct: null, state: "none" }, t, "id"), "3 Desember 2026: tidak ada data pemantauan.");
});

test("dayLabel never rounds a day up to the target it is judged against", () => {
  const day = { date: "2026-12-03", up: 85964, down: 436, unreach: 0, pct: 99.496, state: "breach" };
  assert.ok(dayLabel(day, t, "id", 99.5).includes("99,49%"), dayLabel(day, t, "id", 99.5));
  assert.ok(dayLabel(day, t, "id").includes("99,50%"));
});

test("reasonLabel translates a known code and keeps an unknown one", () => {
  assert.equal(reasonLabel("no_response", t), id["reason.no_response"]);
  assert.equal(reasonLabel("brand_new", t), "brand_new");
  assert.equal(reasonLabel("", t), "—");
});

test("fmtPct never rounds a figure up to the target or to 100", () => {
  assert.equal(fmtPct(99.996), "99,99%");
  assert.equal(fmtPct(99.496, 99.5), "99,49%");
  assert.equal(fmtPct(100), "100,00%");
  assert.equal(fmtPct(99.5, 99.5), "99,50%");
  // Above the target, an outage still keeps the figure under 100.
  assert.equal(fmtPct(99.996, 99.5), "99,99%");
});

test("fmtInstant writes a time in the report's timezone, with its zone", () => {
  assert.equal(fmtInstant("2026-12-17T10:48:00Z", "Asia/Jakarta", "id"), "17 Des, 17.48 WIB");
  assert.equal(fmtInstant("2026-12-17T10:48:00Z", "Asia/Makassar", "id"), "17 Des, 18.48 WITA");
  assert.equal(fmtInstant("2026-12-31T20:00:00Z", "UTC", "en"), "31 Dec, 20:00 UTC");
});
