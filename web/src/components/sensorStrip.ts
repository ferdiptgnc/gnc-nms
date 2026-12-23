// The tiles of the sensor strip on a device page (spec 9.2): the current
// value of each, without the tiles the device has no data for.
import type { Device, Port, Sensor, Series } from "../api";
import { fmtNum } from "../format.ts";
import { peakSeries } from "./chartData.ts";
import { isPhysical } from "./portLayout.ts";

export type TileId = "cpu" | "memory" | "temperature" | "rtt" | "loss" | "ports";
/** Every tile but "ports" is also the kind of its graph. */
export interface Tile { id: TileId; value: string; note?: string }

export interface TileWords { of: (up: number, total: number) => string; adminDown: (n: number) => string }
const WORDS: TileWords = { of: (up, total) => `${up} dari ${total}`, adminDown: (n) => `${n} admin down` };

export function sensorTiles(sensors: Sensor[], ports: Port[], device: Device, words: TileWords = WORDS): Tile[] {
  const of = (kind: string) => sensors.filter((s) => s.kind === kind).map((s) => s.value);
  const tiles: Tile[] = [];
  const cpu = of("cpu");
  if (cpu.length) tiles.push({ id: "cpu", value: `${fmtNum(cpu.reduce((a, b) => a + b, 0) / cpu.length, 0)}%` });
  const memory = of("memory");
  // The fullest pool is the one that runs out.
  if (memory.length) tiles.push({ id: "memory", value: `${fmtNum(Math.max(...memory), 0)}%` });
  const temperature = of("temperature");
  if (temperature.length) tiles.push({ id: "temperature", value: `${fmtNum(Math.max(...temperature), 0)} °C` });
  if (device.last_polled_at) {
    // 0 ms means no ping came back.
    if (device.icmp_rtt_ms > 0) tiles.push({ id: "rtt", value: `${fmtNum(device.icmp_rtt_ms)} ms` });
    tiles.push({ id: "loss", value: `${fmtNum(device.icmp_loss * 100, 0)}%` });
  }
  const physical = ports.filter(isPhysical);
  if (physical.length) {
    const up = physical.filter((p) => p.admin_status !== 2 && p.oper_status === 1).length;
    const off = physical.filter((p) => p.admin_status === 2).length;
    tiles.push({ id: "ports", value: words.of(up, physical.length), ...(off ? { note: words.adminDown(off) } : {}) });
  }
  return tiles;
}

/** The sparkline of a tile: the mean of the CPU cores, else the highest series at each time. */
export function sparkPoints(kind: TileId, series: Series[]): [number, number][] {
  if (kind !== "cpu") return peakSeries(series);
  const at = new Map<number, number[]>();
  for (const s of series) for (const [t, v] of s.points) at.set(t, [...(at.get(t) ?? []), v]);
  return [...at].sort((a, b) => a[0] - b[0]).map(([t, vs]) => [t, vs.reduce((a, b) => a + b, 0) / vs.length]);
}
