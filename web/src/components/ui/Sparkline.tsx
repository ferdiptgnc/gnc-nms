import { sparkPath } from "../chartData";

/** Sparkline draws [time, value] points as a small line. Decorative: show the current value next to it. */
export function Sparkline({ points, w, h, color = "var(--series-1)" }: { points: [number, number][]; w: number; h: number; color?: string }) {
  return (
    <svg className="sparkline" width={w} height={h} viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true">
      <path d={sparkPath(points, w, h)} fill="none" stroke={color} strokeWidth="1.5" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}
