// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { liveRate, keepWindow } from "./liveRate.ts";

const r = (at, inO, outO, hc = true) => ({ at, in_octets: String(inO), out_octets: String(outO), hc, oper_status: 1 });

test("turns two readings into bits per second", () => {
  // 1 250 000 bytes in and 250 000 out over 2 s: 5 Mbps and 1 Mbps.
  assert.deepEqual(liveRate(r(0, 1000, 500), r(2000, 1_251_000, 250_500), 0), { inBps: 5_000_000, outBps: 1_000_000 });
});

test("keeps precision above 2^53 on 64-bit counters", () => {
  const a = r(0, "18446744073709550000", "9007199254740993");
  const b = r(1000, "18446744073709551000", "9007199254741993");
  assert.deepEqual(liveRate(a, b, 0), { inBps: 8000, outBps: 8000 });
});

test("a 32-bit counter that wraps counts the bytes across the wrap", () => {
  const a = r(0, 4_294_967_000, 10, false);
  const b = r(1000, 704, 20, false); // 296 bytes to the wrap, 704 after it
  assert.deepEqual(liveRate(a, b, 0), { inBps: 8000, outBps: 80 });
});

test("a 64-bit counter going back is a reset, not traffic", () => {
  assert.equal(liveRate(r(0, 5000, 10), r(1000, 100, 20), 0), null);
});

test("a wrapped 32-bit value faster than the port is a reboot", () => {
  // 1 Gbps port: going back from 4e9 to 100 would mean ~2.4 Gbps.
  assert.equal(liveRate(r(0, 4_000_000_000, 0, false), r(1000, 100, 0, false), 1_000_000_000), null);
  // The same jump on an unknown speed is taken as a wrap.
  assert.notEqual(liveRate(r(0, 4_000_000_000, 0, false), r(1000, 100, 0, false), 0), null);
});

test("readings that cannot be compared give no rate", () => {
  assert.equal(liveRate(r(1000, 1, 1), r(1000, 2, 2), 0), null, "same time");
  assert.equal(liveRate(r(2000, 1, 1), r(1000, 2, 2), 0), null, "out of order");
  assert.equal(liveRate(r(0, 1, 1, true), r(1000, 2, 2, false), 0), null, "counter width changed");
  assert.equal(liveRate(r(0, "x", 1), r(1000, 2, 2), 0), null, "not a number");
});

test("keeps only the points inside the window ending at the newest", () => {
  const pts = [
    { t: 0, inBps: 1, outBps: 1 },
    { t: 100_000, inBps: 2, outBps: 2 },
    { t: 300_000, inBps: 3, outBps: 3 },
    { t: 400_000, inBps: 4, outBps: 4 },
  ];
  assert.deepEqual(keepWindow(pts, 300_000).map((p) => p.t), [100_000, 300_000, 400_000]);
  assert.deepEqual(keepWindow([], 300_000), []);
});
