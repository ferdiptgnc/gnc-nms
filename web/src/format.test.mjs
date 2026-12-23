// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { fmtBps } from "./format.ts";

test("fmtBps always carries its unit, also for no traffic", () => {
  assert.equal(fmtBps(0), "0 bps");
  assert.equal(fmtBps(1500), "1.50 Kbps");
});
