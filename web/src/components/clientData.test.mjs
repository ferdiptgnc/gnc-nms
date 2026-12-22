// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  SOURCES, STALE_MS, clientState, durationText, expiryText, filterClients, matchesClient, poolView, searchPath, seenText, sourceCounts, staleNote,
} from "./clientData.ts";
import { id } from "../i18n/id.ts";
import { en } from "../i18n/en.ts";

const translator = (dict) => (k, vars) => {
  const s = dict[k] ?? k;
  return vars ? s.replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m)) : s;
};
const t = translator(id);
const tEn = translator(en);
// Instants are written as WIB (UTC+7) wall-clock times of December 2026.
const wib = (day, h, m) => new Date(Date.UTC(2026, 11, day, h - 7, m));
const now = wib(22, 12, 0);
const at = (day, h, m) => wib(day, h, m).toISOString();
const client = (over = {}) => ({
  source: "dhcp", mac: "3c:22:fb:1a:2b:3c", ip: "10.10.1.23", name: "laptop-keuangan", connected: true, expires_at: null, ...over,
});

test("the sources are the four the server knows", () => {
  assert.deepEqual(SOURCES, ["dhcp", "hotspot", "wireless", "capsman"]);
});

test("matchesClient matches part of the name or MAC, and the start of the IP", () => {
  for (const q of ["3C22FB", "3c-22", "3c22.fb1a", "10.10.1.", "keuangan", "KEUANGAN", " keuangan ", ""]) assert.equal(matchesClient(client(), q), true, q);
  for (const q of ["10.10.2.", "10.1.23", "printer"]) assert.equal(matchesClient(client(), q), false, q);
  assert.equal(matchesClient(client({ ip: "", name: "" }), "10.10."), false);
  // Separators alone are not a MAC fragment, which would match every MAC.
  assert.equal(matchesClient(client({ ip: "", name: "" }), ":"), false);
});

const list = [
  client({ mac: "aa:00:00:00:00:01", name: "satu" }),
  client({ mac: "aa:00:00:00:00:02", name: "dua" }),
  client({ mac: "aa:00:00:00:00:03", name: "tamu", source: "hotspot" }),
  client({ mac: "aa:00:00:00:00:04", name: "lama", connected: false }),
];
const names = (xs) => xs.map((c) => c.name);

test("filterClients narrows by connection, source and search text", () => {
  assert.deepEqual(names(filterClients(list, { q: "", source: "", showGone: false })), ["satu", "dua", "tamu"]);
  assert.deepEqual(names(filterClients(list, { q: "", source: "", showGone: true })), ["satu", "dua", "tamu", "lama"]);
  assert.deepEqual(names(filterClients(list, { q: "", source: "hotspot", showGone: true })), ["tamu"]);
  assert.deepEqual(names(filterClients(list, { q: "du", source: "", showGone: true })), ["dua"]);
});

test("sourceCounts counts what each source chip would show", () => {
  assert.deepEqual(sourceCounts(list, false), { all: 3, dhcp: 2, hotspot: 1, wireless: 0, capsman: 0 });
  assert.deepEqual(sourceCounts(list, true), { all: 4, dhcp: 3, hotspot: 1, wireless: 0, capsman: 0 });
});

test("durationText shows the two largest units", () => {
  assert.equal(durationText(22320, t), "6 j 12 m");
  assert.equal(durationText(3900, t), "1 j 05 m");
  assert.equal(durationText(720, t), "12 m");
  assert.equal(durationText(30, t), "< 1 m");
  assert.equal(durationText(183600, t), "2 h 3 j");
});

test("expiryText shows the lease time left, or when it ran out", () => {
  const lease = client({ expires_at: at(22, 18, 12) });
  assert.equal(expiryText(lease, now, t, "id"), "lease 6 j 12 m");
  assert.equal(expiryText(client({ connected: false, expires_at: at(22, 9, 14) }), now, t, "id"), "habis 09.14");
  assert.equal(expiryText(client({ connected: false, expires_at: at(21, 9, 14) }), now, t, "id"), "habis 21 Des 09.14");
  assert.equal(expiryText(client({ source: "hotspot" }), now, t, "id"), "—");
  // A row not refreshed since its lease ran out has no time left to show.
  assert.equal(expiryText(client({ expires_at: at(22, 9, 14) }), now, t, "id"), "habis 09.14");
  // A client that left before its lease ran out: the lease end says nothing.
  assert.equal(expiryText(client({ connected: false, expires_at: at(22, 18, 12) }), now, t, "id"), "—");
});

test("clientState greys out a connected row whose data is old", () => {
  assert.equal(STALE_MS, 15 * 60 * 1000);
  assert.equal(clientState(client({ last_seen: at(22, 11, 50) }), now), "on");
  assert.equal(clientState(client({ last_seen: at(22, 11, 45) }), now), "on"); // exactly 15 minutes
  assert.equal(clientState(client({ last_seen: at(22, 11, 44) }), now), "old");
  assert.equal(clientState(client({ last_seen: at(20, 8, 0) }), now), "old");
  assert.equal(clientState(client({ connected: false, last_seen: at(22, 11, 59) }), now), "off");
  assert.equal(clientState(client({ connected: false, last_seen: at(20, 8, 0) }), now), "off");
});

test("seenText says how recent the last sighting is", () => {
  assert.equal(seenText(at(22, 11, 57), now, t, "id"), "baru saja");
  assert.equal(seenText(at(22, 11, 51), now, t, "id"), "baru saja");
  assert.equal(seenText(at(22, 11, 50), now, t, "id"), "hari ini 11.50");
  assert.equal(seenText(at(22, 9, 10), now, t, "id"), "hari ini 09.10");
  assert.equal(seenText(at(21, 23, 5), now, t, "id"), "kemarin 23.05");
  assert.equal(seenText(at(20, 8, 0), now, t, "id"), "20 Des 08.00");
});

test("staleNote speaks up for a failing source", () => {
  const s = { source: "dhcp", last_run_at: at(22, 11, 55), last_ok_at: at(22, 11, 50), last_error: "" };
  assert.equal(staleNote(s, t, "id", now), null);
  const failed = { ...s, last_error: "Sertifikat router berubah" };
  assert.equal(staleNote(failed, t, "id", now), "DHCP: data terakhir 11.50. Pengambilan terakhir gagal: Sertifikat router berubah");
  assert.equal(staleNote({ ...failed, last_ok_at: null }, t, "id", now), "DHCP: belum pernah berhasil diambil. Sertifikat router berubah");
  // Data from an earlier day than today carries its date.
  assert.equal(staleNote({ ...failed, last_ok_at: at(20, 8, 0) }, t, "id", now), "DHCP: data terakhir 20 Des 08.00. Pengambilan terakhir gagal: Sertifikat router berubah");
  // Even when the failing fetch was on that same earlier day.
  assert.equal(
    staleNote({ ...failed, last_ok_at: at(21, 8, 0), last_run_at: at(21, 8, 5) }, t, "id", now),
    "DHCP: data terakhir 21 Des 08.00. Pengambilan terakhir gagal: Sertifikat router berubah",
  );
});

test("staleNote speaks up for a source that stopped without failing", () => {
  const s = (ok) => ({ source: "dhcp", last_run_at: ok, last_ok_at: ok, last_error: "" });
  assert.equal(staleNote(s(at(22, 11, 45)), t, "id", now), null); // exactly 15 minutes
  assert.equal(staleNote(s(at(22, 11, 44)), t, "id", now), "DHCP: data terakhir 11.44. Belum diperbarui sejak itu.");
  assert.equal(staleNote(s(at(21, 8, 0)), t, "id", now), "DHCP: data terakhir 21 Des 08.00. Belum diperbarui sejak itu.");
  assert.equal(staleNote({ ...s(null), last_run_at: at(22, 8, 0) }, t, "id", now), null);
  assert.equal(staleNote(s(at(22, 11, 44)), tEn, "en", now), "DHCP: last data 11:44. Not updated since.");
});

test("poolView shows a pool's use, its share with one decimal, and turns hot from 90%", () => {
  assert.deepEqual(poolView({ name: "pool-tamu", used: 10, size: 11, percent: 1000 / 11 }, t), {
    use: "10 dari 11 alamat", percent: "90.9%", width: 90.9, hot: true,
  });
  assert.deepEqual(poolView({ name: "pool-kantor", used: 4, size: 245, percent: 400 / 245 }, t), {
    use: "4 dari 245 alamat", percent: "1.6%", width: 1.6, hot: false,
  });
  assert.equal(poolView({ name: "p", used: 179, size: 200, percent: 89.5 }, t).hot, false);
  assert.equal(poolView({ name: "p", used: 9, size: 10, percent: 90 }, t).hot, true);
  assert.equal(poolView({ name: "p", used: 0, size: 10, percent: 0 }, t).percent, "0.0%");
  assert.equal(poolView({ name: "p", used: 12, size: 10, percent: 120 }, t).width, 100);
});

test("times and days are WIB whatever the local time zone is", () => {
  const zone = process.env.TZ;
  try {
    for (const tz of ["UTC", "America/Los_Angeles", "Pacific/Kiritimati"]) {
      process.env.TZ = tz;
      // 23.30 WIB on 22 Dec is 16.30 UTC; 00.30 WIB on 23 Dec is still 22 Dec in UTC.
      const late = at(22, 23, 30);
      const next = wib(23, 0, 30);
      assert.equal(seenText(late, next, t, "id"), "kemarin 23.30", tz);
      assert.equal(seenText(at(23, 0, 5), next, t, "id"), "hari ini 00.05", tz);
      assert.equal(seenText(late, wib(24, 12, 0), t, "id"), "22 Des 23.30", tz);
      const gone = client({ connected: false, expires_at: late });
      assert.equal(expiryText(gone, wib(22, 23, 50), t, "id"), "habis 23.30", tz);
      assert.equal(expiryText(gone, next, t, "id"), "habis 22 Des 23.30", tz);
      const s = { source: "dhcp", last_ok_at: late, last_run_at: at(22, 23, 35), last_error: "x" };
      assert.equal(staleNote(s, t, "id", wib(22, 23, 40)), "DHCP: data terakhir 23.30. Pengambilan terakhir gagal: x", tz);
      assert.equal(staleNote({ ...s, last_run_at: at(23, 0, 30) }, t, "id", next), "DHCP: data terakhir 22 Des 23.30. Pengambilan terakhir gagal: x", tz);
      assert.equal(clientState(client({ last_seen: late }), next), "old", tz);
    }
  } finally {
    if (zone === undefined) delete process.env.TZ;
    else process.env.TZ = zone;
  }
});

test("searchPath builds the search request", () => {
  assert.equal(searchPath({ q: " laptop ", source: "", showGone: false }), "/clients?q=laptop&connected=true");
  assert.equal(searchPath({ q: "3c:22", source: "dhcp", showGone: true, tenant: 4 }), "/clients?q=3c%3A22&source=dhcp&tenant=4");
});
