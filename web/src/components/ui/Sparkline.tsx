import { sparkDots, sparkPath } from "../chartData";

/** Sparkline draws [time, value] points as a small line. Decorative: show the current value next to it. */
export function Sparkline({
  points,
  w,
  h,
  color = "var(--series-1)",
  window,
}: {
  points: [number, number][];
  w: number;
  h: number;
  color?: string;
  /** The time range of the x axis; without it the points fill the width. */
  window?: [number, number];
}) {
  return (
    <svg className="sparkline" width={w} height={h} viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true">
      <path d={sparkPath(points, w, h, window)} fill="none" stroke={color} strokeWidth="1.5" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
      <path d={sparkDots(points, w, h, window)} fill="none" stroke={color} strokeWidth="3.5" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}
