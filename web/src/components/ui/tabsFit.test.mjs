import assert from "node:assert/strict";
import { test } from "node:test";
import { fitTabs } from "./tabsFit.ts";

test("fitTabs keeps every tab when they all fit, without reserving room for More", () => {
  assert.deepEqual(fitTabs([80, 80, 80], 300, 60), { visible: 3 });
  assert.deepEqual(fitTabs([100, 100, 100], 300, 60), { visible: 3 });
});

test("fitTabs leaves room for the More button when tabs overflow", () => {
  assert.deepEqual(fitTabs([80, 80, 80, 80], 300, 60), { visible: 2 });
  assert.deepEqual(fitTabs([80, 80, 80, 80], 301, 60), { visible: 3 });
});

test("fitTabs handles no tabs and no room", () => {
  assert.deepEqual(fitTabs([], 100, 60), { visible: 0 });
  assert.deepEqual(fitTabs([80, 80], 50, 60), { visible: 0 });
});

test("fitTabs counts the gaps between tabs and before the More button", () => {
  // Three 100px tabs fill 300px only without gaps; with 4px gaps they need 308px.
  assert.deepEqual(fitTabs([100, 100, 100], 308, 60, 4), { visible: 3 });
  assert.deepEqual(fitTabs([100, 100, 100], 307, 60, 4), { visible: 2 });
  // Two tabs, two gaps and More take 228px, and need slack on top of that.
  assert.deepEqual(fitTabs([80, 80, 80, 80], 229, 60, 4), { visible: 2 });
  assert.deepEqual(fitTabs([80, 80, 80, 80], 228, 60, 4), { visible: 1 });
});
