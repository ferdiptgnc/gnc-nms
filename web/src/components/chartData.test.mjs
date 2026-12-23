// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { align, legendLabel, peakSeries, sparkDots, sparkPath } from "./chartData.ts";
import { id } from "../i18n/id.ts";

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

test("peakSeries keeps the highest value at each time, in time order", () => {
  const cpu1 = { label: "CPU 1", points: [[120, 5], [0, 10], [60, 30]] };
  const cpu2 = { label: "CPU 2", points: [[0, 20], [60, 15], [180, 7]] };
  assert.deepEqual(peakSeries([cpu1, cpu2]), [[0, 20], [60, 30], [120, 5], [180, 7]]);
  assert.deepEqual(peakSeries([]), []);
});

test("sparkPath scales points into the box, highest value at the top", () => {
  assert.equal(sparkPath([[0, 0], [50, 5], [100, 10]], 100, 22), "M0,21L50,11L100,1");
});

test("sparkPath breaks the line where samples stop for a while", () => {
  const path = sparkPath([[0, 1], [60, 2], [120, 3], [900, 3], [960, 1]], 96, 22);
  assert.equal(path.split("M").length - 1, 2);
});

test("sparkPath draws a flat series across the middle, and nothing without data", () => {
  assert.equal(sparkPath([[0, 4], [60, 4]], 60, 22), "M0,11L60,11");
  assert.equal(sparkPath([], 60, 22), "");
});

test("sparkPath places samples within the requested time window", () => {
  // Data for the last quarter of the window only: the line starts at 3/4 of the width.
  assert.equal(sparkPath([[750, 0], [1000, 10]], 100, 22, [0, 1000]), "M75,21L100,1");
});

test("built-in series names are translated, a poller's row labels are shown as the device sends them", () => {
  const tr = (k) => id[k] ?? k;
  assert.equal(legendLabel("traffic", "in", undefined, tr), "Masuk");
  assert.equal(legendLabel("cpu", "CPU 1", undefined, tr), "CPU 1");
  assert.equal(legendLabel("poller", "in", undefined, tr), "in");
  assert.equal(legendLabel("poller_counter", "out", undefined, tr), "out");
});

test("a series whose own label means nothing takes the name it is given", () => {
  const tr = (k) => id[k] ?? k;
  assert.equal(legendLabel("poller", "0", "leases", tr), "leases");
  assert.equal(legendLabel("poller_rows", "", "jumlah baris", tr), "jumlah baris");
});

test("sparkDots marks the samples that no line reaches", () => {
  // one sample alone in the window
  assert.equal(sparkDots([[750, 3]], 100, 22, [0, 1000]), "M75,11h0");
  // samples on both sides of gaps: only the lone one in the middle gets a dot
  assert.equal(sparkDots([[0, 0], [60, 0], [500, 10], [940, 0], [1000, 0]], 100, 22, [0, 1000]), "M50,1h0");
  assert.equal(sparkDots([[0, 1], [60, 2]], 100, 22), "");
  assert.equal(sparkDots([], 100, 22), "");
});
