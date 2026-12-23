// Run with: npm test (node --test with TypeScript type stripping).
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { debounced } from "./live.ts";

const ev = (type, device_id) => ({ type, tenant_id: 1, data: { device_id } });

test("an event the predicate refuses does not replace the pending one", () => {
  mock.timers.enable({ apis: ["setTimeout"] });
  const seen = [];
  const d = debounced(["device"], (e) => seen.push(e.data.device_id), 800, (e) => e.data.device_id === 1);
  d.listener(ev("device", 1));
  d.listener(ev("device", 2)); // another device, within the window
  d.listener(ev("alert", 1)); // a type not asked for
  mock.timers.tick(800);
  assert.deepEqual(seen, [1]);
  mock.timers.reset();
});

test("events of one window call once with the newest, and cancel stops the call", () => {
  mock.timers.enable({ apis: ["setTimeout"] });
  const seen = [];
  const d = debounced(["device"], (e) => seen.push(e.data.device_id), 800);
  d.listener(ev("device", 1));
  d.listener(ev("device", 2));
  mock.timers.tick(800);
  d.listener(ev("device", 3));
  d.cancel();
  mock.timers.tick(800);
  assert.deepEqual(seen, [2]);
  mock.timers.reset();
});
