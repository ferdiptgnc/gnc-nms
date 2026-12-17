// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { align } from "./chartData.ts";

const every = (start, step, n, value = 1) => Array.from({ length: n }, (_, i) => [start + i * step, value]);

test("pads the window ends so a single sample spans the requested range", () => {
  const [xs, ys] = align([{ label: "cpu", points: [[1000, 5]] }], 0, 3600);
  assert.deepEqual(xs, [0, 1000, 3600]);
  assert.deepEqual(ys, [null, 5, null]);
});

test("keeps a steady series continuous", () => {
  const [xs, ys] = align([{ label: "cpu", points: every(0, 300, 10) }]);
  assert.equal(xs.length, 10);
  assert.ok(ys.every((v) => v !== null));
});

test("a single missed step stays connected", () => {
  const [xs, ys] = align([{ label: "cpu", points: [[0, 1], [300, 1], [900, 1], [1200, 1]] }]);
  assert.deepEqual(xs, [0, 300, 900, 1200]);
  assert.ok(ys.every((v) => v !== null));
});

test("a stretch without data is drawn as a break, not a straight line", () => {
  // polled until 18:05, server off overnight, polled again from 06:50
  const before = every(0, 300, 4);
  const after = every(43200, 300, 3);
  const [xs, ys] = align([{ label: "cpu", points: [...before, ...after] }]);
  assert.deepEqual(xs, [0, 300, 600, 900, 1200, 43200, 43500, 43800]);
  assert.deepEqual(ys, [1, 1, 1, 1, null, 1, 1, 1]);
});

test("the break applies to every series of the chart", () => {
  const points = [...every(0, 300, 3), ...every(36000, 300, 2)];
  const [xs, inn, out] = align([
    { label: "in", points },
    { label: "out", points: points.map(([x]) => [x, 2]) },
  ]);
  const gap = xs.indexOf(900);
  assert.ok(gap > 0, "a null point is inserted one step after the last sample");
  assert.equal(inn[gap], null);
  assert.equal(out[gap], null);
});
