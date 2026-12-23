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

/**
 * legendLabel names a series in the legend. Built-in series ("in", "out")
 * are translated; a poller's row labels are the device's own words and are
 * shown as they are. fixed replaces a label that means nothing on its own.
 */
export function legendLabel(kind: string, label: string, fixed: string | undefined, translate: (key: string) => string): string {
  if (fixed) return fixed;
  if (kind.startsWith("poller")) return label;
  const k = `chart.${label}`;
  const s = translate(k);
  return s === k ? label : s;
}

/** peakSeries folds several series (CPU cores, temperature sensors) into the highest value at each time. */
export function peakSeries(series: Series[]): [number, number][] {
  const peak = new Map<number, number>();
  for (const s of series) {
    for (const [t, v] of s.points) {
      const cur = peak.get(t);
      if (cur === undefined || v > cur) peak.set(t, v);
    }
  }
  return Array.from(peak.entries()).sort((a, b) => a[0] - b[0]);
}

const round1 = (n: number) => Math.round(n * 10) / 10;

/** plotSpark places time-ordered points in a w×h box; jump marks one that no line reaches from the left. */
function plotSpark(points: [number, number][], w: number, h: number, window?: [number, number]) {
  if (points.length === 0) return [];
  // With a window the x axis matches the chart's time range, so a device
  // with only recent data draws a short line at the right end.
  const [t0, t1] = window ?? [points[0][0], points[points.length - 1][0]];
  let lo = Infinity;
  let hi = -Infinity;
  let step = Infinity;
  points.forEach(([t, v], i) => {
    lo = Math.min(lo, v);
    hi = Math.max(hi, v);
    if (i > 0) step = Math.min(step, t - points[i - 1][0]);
  });
  const x = (t: number) => (t1 === t0 ? 0 : round1(((t - t0) / (t1 - t0)) * w));
  const y = (v: number) => (hi === lo ? round1(h / 2) : round1(h - 1 - ((v - lo) / (hi - lo)) * (h - 2)));
  return points.map(([t, v], i) => ({ x: x(t), y: y(v), jump: i === 0 || t - points[i - 1][0] > GAP_STEPS * step }));
}

/**
 * sparkPath draws time-ordered points as an SVG path in a w×h box, highest
 * value at the top with a 1px inset so the stroke is not clipped. Like the
 * full chart, it breaks the line where samples stop for a while.
 */
export function sparkPath(points: [number, number][], w: number, h: number, window?: [number, number]): string {
  return plotSpark(points, w, h, window)
    .map((p) => `${p.jump ? "M" : "L"}${p.x},${p.y}`)
    .join("");
}

/** sparkDots is a zero-length stroke, drawn round as a dot, for every sample with no line on either side. */
export function sparkDots(points: [number, number][], w: number, h: number, window?: [number, number]): string {
  return plotSpark(points, w, h, window)
    .filter((p, i, all) => p.jump && (all[i + 1]?.jump ?? true))
    .map((p) => `M${p.x},${p.y}h0`)
    .join("");
}
