// Pure data helpers for Chart, kept free of uPlot and the DOM so they can be
// tested with node --test.
import type { Series } from "../api";

/** uPlot's column layout: x values, then one column per series. */
export type Aligned = [number[], ...(number | null)[][]];

/** A jump longer than this many steps means no data in between. */
const GAP_STEPS = 2.5;

/**
 * align merges series that may have different timestamps into uPlot
 * columns. With a window [from, to] it pads both ends with empty points so
 * the x axis always spans the requested range, even with one sample.
 *
 * Where samples stop for a while (device unreachable, server off) it adds an
 * empty point one step after the last sample, so uPlot breaks the line
 * instead of drawing a straight line across time it never measured. The
 * step is the smallest spacing between samples, which is the query step.
 */
export function align(series: Series[], from?: number, to?: number): Aligned {
  const samples = Array.from(new Set(series.flatMap((s) => s.points.map((p) => p[0])))).sort((a, b) => a - b);
  let step = Infinity;
  for (let i = 1; i < samples.length; i++) step = Math.min(step, samples[i] - samples[i - 1]);
  const ts = new Set(samples);
  if (Number.isFinite(step) && step > 0) {
    for (let i = 1; i < samples.length; i++) {
      if (samples[i] - samples[i - 1] > GAP_STEPS * step) ts.add(samples[i - 1] + step);
    }
  }
  if (from !== undefined && to !== undefined) {
    ts.add(from);
    ts.add(to);
  }
  const xs = Array.from(ts).sort((a, b) => a - b);
  const index = new Map(xs.map((x, i) => [x, i]));
  const cols = series.map((s) => {
    const col: (number | null)[] = new Array(xs.length).fill(null);
    for (const [x, y] of s.points) col[index.get(x)!] = y;
    return col;
  });
  return [xs, ...cols];
}
