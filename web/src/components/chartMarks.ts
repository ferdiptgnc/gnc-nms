// What the device charts draw on top of their series (spec 9.3): lines for
// reboots and status changes, bands while an alert was open, and the alert
// threshold. Pure, so node --test can run it.
import type { Alert, Event, Thresholds } from "../api";

export interface Marks {
  lines: { ts: number; label: string }[];
  bands: { from: number; to: number }[];
  threshold?: { value: number; label: string };
}

export interface MarkOptions {
  /** The chart's port; absent on device charts. */
  ifIndex?: number;
  /** The database id of that port, which is what an alert names. */
  portId?: number;
  kind: string;
  speedBps?: number;
  /** The window of the chart, in seconds since 1970. */
  from: number;
  to: number;
  /** "Ambang alert" in the reader's language. */
  thresholdText?: string;
}

const LINES: Record<string, string> = { rebooted: "Reboot", became_down: "Down", became_up: "Up" };

/** The rule kind whose threshold each chart shows, and the unit of its label. */
const RULES: Record<string, { rule: keyof Thresholds; unit: string }> = {
  traffic: { rule: "if_util_high", unit: "%" },
  cpu: { rule: "cpu_high", unit: "%" },
  memory: { rule: "mem_high", unit: "%" },
  temperature: { rule: "temp_high", unit: " °C" },
};

export function marks(events: Event[], alerts: Alert[], thresholds: Thresholds, opts: MarkOptions): Marks {
  const { from, to } = opts;
  const seconds = (iso: string) => Date.parse(iso) / 1000;

  const lines = events
    .filter((e) => LINES[e.kind])
    .map((e) => ({ ts: seconds(e.created_at), label: LINES[e.kind] }))
    .filter((l) => l.ts >= from && l.ts <= to)
    .sort((a, b) => a.ts - b.ts);

  // A device alert shows on every chart, a port alert only on that port's.
  const bands = alerts
    .filter((a) => a.port_id == null || (opts.ifIndex !== undefined && a.port_id === opts.portId))
    .map((a) => ({ from: seconds(a.started_at), to: a.resolved_at ? seconds(a.resolved_at) : to }))
    .filter((b) => b.from < to && b.to > from)
    .map((b) => ({ from: Math.max(b.from, from), to: Math.min(b.to, to) }));

  const out: Marks = { lines, bands };
  const rule = RULES[opts.kind];
  const pct = rule && thresholds[rule.rule];
  if (pct !== undefined) {
    // Utilisation is a share of the port's speed: without one there is no line.
    const value = opts.kind === "traffic" ? (opts.speedBps ? (pct * opts.speedBps) / 100 : undefined) : pct;
    if (value !== undefined) out.threshold = { value, label: `${opts.thresholdText ?? "Ambang alert"} ${pct}${rule.unit}` };
  }
  return out;
}

/** A threshold is on the scale once the data reaches this share of it. */
const NEAR = 0.25;

/**
 * yRange is the y axis of a chart over data from min to max. It makes room for
 * the threshold only when the data comes near it: a far higher line would
 * flatten the data to nothing, so the legend says it is off the scale instead.
 */
export function yRange(min: number | null | undefined, max: number | null | undefined, threshold?: number): [number, number] {
  const data = max ?? 0;
  const top = threshold !== undefined && data >= NEAR * threshold ? Math.max(data, threshold) : data;
  return [Math.min(0, min ?? 0), top > 0 ? top * 1.1 : 1];
}
