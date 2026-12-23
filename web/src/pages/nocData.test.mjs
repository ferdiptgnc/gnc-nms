import assert from "node:assert/strict";
import { test } from "node:test";
import { fmtTimer, nextScreen, orderTiles, parseNocQuery, SCREENS, startRotation, tileMode, wallOrder, ROTATE_MS } from "./nocData.ts";
import { id } from "../i18n/id.ts";

const two = { screen: 1, paused: false, total: 2 };

test("the screen advances every 30 s and wraps", () => {
  assert.equal(ROTATE_MS, 30_000);
  assert.equal(nextScreen(two, 29_999).screen, 1);
  const second = nextScreen(two, 30_000);
  assert.equal(second.screen, 2);
  assert.equal(nextScreen(second, 30_000).screen, 1);
});

test("the rotation runs over the three screens and layar=3 pins the last", () => {
  assert.equal(SCREENS, 3);
  let r = startRotation(parseNocQuery(""), SCREENS);
  const seen = [r.screen];
  for (let i = 0; i < 3; i++) seen.push((r = nextScreen(r, ROTATE_MS)).screen);
  assert.deepEqual(seen, [1, 2, 3, 1]);
  assert.deepEqual(startRotation(parseNocQuery("?layar=3"), SCREENS), { screen: 3, paused: true, total: 3 });
});

test("a paused rotation holds", () => {
  assert.equal(nextScreen({ ...two, paused: true }, 90_000).screen, 1);
});

test("a pinned screen ignores ticks", () => {
  const r = startRotation(parseNocQuery("?layar=2"), 2);
  assert.equal(r.screen, 2);
  assert.equal(nextScreen(r, 90_000).screen, 2);
});

test("startRotation: rotating from screen 1 unless switched off", () => {
  assert.deepEqual(startRotation(parseNocQuery(""), 2), two);
  assert.deepEqual(startRotation(parseNocQuery("?putar=0"), 2), { screen: 1, paused: true, total: 2 });
});

test("parseNocQuery reads layar, putar and pelanggan", () => {
  assert.deepEqual(parseNocQuery("?layar=2&putar=0&pelanggan=5"), { pinned: 2, rotate: false, tenant: 5 });
  assert.deepEqual(parseNocQuery(""), { rotate: true });
  assert.deepEqual(parseNocQuery("?layar=9&pelanggan=abc&putar=1"), { rotate: true });
});

const device = (tenant_id, status, location = "") => ({ tenant_id, status, location, hostname: `d${tenant_id}-${status}` });

test("orderTiles: down first, then warning or unreachable, then by name", () => {
  const tenants = [
    { id: 1, name: "Alfa" },
    { id: 2, name: "Bravo" },
    { id: 3, name: "Charlie" },
    { id: 4, name: "Delta" },
    { id: 5, name: "Empty" },
    { id: 6, name: "Aaron" },
  ];
  const devices = [device(1, "up"), device(2, "warning"), device(3, "up"), device(3, "down"), device(4, "unreachable"), device(6, "up")];
  const tiles = orderTiles(tenants, devices);
  assert.deepEqual(tiles.map((t) => t.name), ["Charlie", "Bravo", "Delta", "Aaron", "Alfa"]);
  // Problem devices come first in a tile, and each state is counted.
  assert.deepEqual(tiles[0].devices.map((d) => d.status), ["down", "up"]);
  assert.equal(tiles[0].counts.down, 1);
  assert.equal(tiles[0].counts.up, 1);
});

test("tileMode switches to a bar above 200 devices", () => {
  assert.equal(tileMode(200), "cells");
  assert.equal(tileMode(201), "bar");
});

test("fmtTimer counts h:mm:ss below a day, days and hours from then on", () => {
  const t = (k, v) => id[k].replace(/\{(\w+)\}/g, (_, n) => String(v[n]));
  assert.equal(fmtTimer(18968, t), "5:16:08");
  assert.equal(fmtTimer(252, t), "0:04:12");
  assert.equal(fmtTimer(-3, t), "0:00:00");
  assert.equal(fmtTimer(24 * 3600 - 0.5, t), "23:59:59");
  assert.equal(fmtTimer(24 * 3600, t), "1 h 0 j");
  assert.equal(fmtTimer(142 * 3600 + 61, t), "5 h 22 j");
});

test("wallOrder: severity, then unacknowledged, then newest; resolved left out", () => {
  const alert = (id, severity, state, minute) => ({ id, severity, state, started_at: `2026-12-23T10:${minute}:00Z` });
  const list = [
    alert(1, "warning", "firing", "50"),
    alert(2, "critical", "acknowledged", "00"),
    alert(3, "info", "firing", "59"),
    alert(4, "critical", "firing", "10"),
    alert(5, "critical", "firing", "20"),
    alert(6, "warning", "acknowledged", "55"),
    alert(7, "critical", "resolved", "58"),
  ];
  assert.deepEqual(wallOrder(list).map((a) => a.id), [5, 4, 2, 1, 6, 3]);
  assert.equal(list[0].id, 1); // the input is left as it was
});
