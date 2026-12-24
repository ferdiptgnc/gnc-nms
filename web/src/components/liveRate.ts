// Live traffic from raw octet counters (GET /devices/{id}/ports/{ifIndex}/live).
// Counters arrive as decimal strings: a 64-bit counter can pass 2^53, so the
// differences are taken with BigInt and only the result becomes a number.

export interface LiveReading {
  /** Unix milliseconds of the read. */
  at: number;
  in_octets: string;
  out_octets: string;
  /** 64-bit counters; false means 32-bit ones, which wrap at 2^32. */
  hc: boolean;
  oper_status: number;
}

export interface LivePoint {
  /** Unix milliseconds. */
  t: number;
  inBps: number;
  outBps: number;
}

const WRAP32 = 2n ** 32n;
/** A rate this far above the port speed is not traffic (a reboot or a reset). */
const SPEED_SLACK = 1.1;

function big(s: string): bigint | null {
  if (!/^\d+$/.test(s)) return null;
  return BigInt(s);
}

/** delta is the octets counted between two values, or null after a reset. */
function delta(prev: string, cur: string, hc: boolean): bigint | null {
  const a = big(prev);
  const b = big(cur);
  if (a === null || b === null) return null;
  if (b >= a) return b - a;
  // A 64-bit counter does not wrap in practice: going back means a reset.
  return hc ? null : b + WRAP32 - a;
}

/**
 * liveRate turns two readings into bits per second, or null when they cannot
 * be compared: no time between them, a counter reset, a change of counter
 * width, or a rate above speedBps (0: unknown speed) that only a reboot of a
 * device with 32-bit counters explains.
 */
export function liveRate(prev: LiveReading, cur: LiveReading, speedBps: number): { inBps: number; outBps: number } | null {
  const seconds = (cur.at - prev.at) / 1000;
  if (!(seconds > 0) || prev.hc !== cur.hc) return null;
  const dIn = delta(prev.in_octets, cur.in_octets, cur.hc);
  const dOut = delta(prev.out_octets, cur.out_octets, cur.hc);
  if (dIn === null || dOut === null) return null;
  const inBps = (Number(dIn) * 8) / seconds;
  const outBps = (Number(dOut) * 8) / seconds;
  if (speedBps > 0 && (inBps > speedBps * SPEED_SLACK || outBps > speedBps * SPEED_SLACK)) return null;
  return { inBps, outBps };
}

/** keepWindow drops points older than windowMs before the newest one. */
export function keepWindow(points: LivePoint[], windowMs: number): LivePoint[] {
  if (points.length === 0) return points;
  const from = points[points.length - 1].t - windowMs;
  return points.filter((p) => p.t >= from);
}
