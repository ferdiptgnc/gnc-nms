import assert from "node:assert/strict";
import { test } from "node:test";
import { stepIndex } from "./listNav.ts";

test("stepIndex moves with the arrow keys and wraps around", () => {
  assert.equal(stepIndex("ArrowDown", 0, 3), 1);
  assert.equal(stepIndex("ArrowDown", 2, 3), 0);
  assert.equal(stepIndex("ArrowUp", 0, 3), 2);
});

test("stepIndex jumps with Home and End", () => {
  assert.equal(stepIndex("Home", 2, 3), 0);
  assert.equal(stepIndex("End", 0, 3), 2);
});

test("stepIndex ignores other keys and empty lists", () => {
  assert.equal(stepIndex("a", 0, 3), null);
  assert.equal(stepIndex("ArrowDown", 0, 0), null);
});
