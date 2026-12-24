// Live traffic of one port: reads its counters every 2 seconds while shown and
// draws the last 5 minutes. Nothing is stored; the history charts come from the
// regular 60-second polling. Reading stops while the browser tab is hidden and
// after 10 minutes, so that a forgotten page does not keep reading a device.
import { useEffect, useRef, useState } from "react";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";
import { api, ApiError, type Port } from "../api";
import { useI18n } from "../i18n";
import { fmtBps } from "../format";
import { colors, seriesColors } from "../theme";
import { errText } from "./ui";
import { keepWindow, liveRate, type LivePoint, type LiveReading } from "./liveRate";

const EVERY_MS = 2000;
const WINDOW_MS = 5 * 60 * 1000;
const RUN_FOR_MS = 10 * 60 * 1000;

/** Failures that will not go away by asking again. */
const FINAL = new Set([400, 403, 404, 409, 429, 503]);

type State = { kind: "running" } | { kind: "paused"; why: "timeout" | "hidden" } | { kind: "stopped"; error: string };

export function LiveTraffic({ deviceId, port, height = 240 }: { deviceId: number; port: Port; height?: number }) {
  const { t, locale } = useI18n();
  const box = useRef<HTMLDivElement>(null);
  const plot = useRef<uPlot | null>(null);
  const [points, setPoints] = useState<LivePoint[]>([]);
  const [state, setState] = useState<State>({ kind: "running" });
  const [retry, setRetry] = useState("");
  const [oper, setOper] = useState(port.oper_status);
  const [run, setRun] = useState(0); // bumped by Lanjutkan to start a new 10 minutes

  // Reading loop.
  useEffect(() => {
    if (state.kind !== "running") return;
    let live = true;
    let prev: LiveReading | null = null;
    let timer = 0;
    const started = Date.now();
    const tick = async () => {
      if (Date.now() - started >= RUN_FOR_MS) {
        setState({ kind: "paused", why: "timeout" });
        return;
      }
      try {
        const cur = await api.get<LiveReading>(`/devices/${deviceId}/ports/${port.if_index}/live`);
        if (!live) return;
        setRetry("");
        setOper(cur.oper_status);
        // A reading shared with another viewer can repeat; it adds no point.
        if (prev && cur.at > prev.at) {
          const rate = liveRate(prev, cur, port.speed_bps);
          if (rate) setPoints((ps) => keepWindow([...ps, { t: cur.at, ...rate }], WINDOW_MS));
        }
        if (!prev || cur.at > prev.at) prev = cur;
      } catch (e) {
        if (!live) return;
        if (e instanceof ApiError && FINAL.has(e.status)) {
          setState({ kind: "stopped", error: e.message });
          return;
        }
        setRetry(errText(e, t));
      }
      if (live) timer = window.setTimeout(tick, EVERY_MS);
    };
    void tick();
    const onVisible = () => {
      if (document.hidden) setState({ kind: "paused", why: "hidden" });
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      live = false;
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [deviceId, port.if_index, port.speed_bps, state.kind, run, t]);

  // A tab hidden only for a while picks up again by itself.
  useEffect(() => {
    if (state.kind !== "paused" || state.why !== "hidden") return;
    const onVisible = () => {
      if (!document.hidden) setState({ kind: "running" });
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  }, [state]);

  // The plot, made once per port.
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const clock = new Intl.DateTimeFormat(locale === "en" ? "en-GB" : "id-ID", {
      timeZone: "Asia/Jakarta", hour12: false, hour: "2-digit", minute: "2-digit", second: "2-digit",
    });
    const opts: uPlot.Options = {
      width: el.clientWidth || 600,
      height,
      legend: { show: false },
      cursor: { drag: { x: false, y: false } },
      scales: { x: { time: true }, y: { range: (_u, _min, max) => [0, Math.max(max * 1.15, 1000)] } },
      axes: [
        {
          stroke: colors.muted,
          grid: { stroke: colors.line, width: 1 },
          ticks: { stroke: colors.line },
          space: 90, // room for "15.20.45" with a gap
          values: (_u, splits) => splits.map((v) => (v == null ? "" : clock.format(new Date(v * 1000)))),
        },
        {
          stroke: colors.muted,
          grid: { stroke: colors.line, width: 1 },
          ticks: { show: false },
          size: 72,
          values: (_u, vals) => vals.map((v) => (v == null ? "" : fmtBps(v))),
        },
      ],
      series: [
        {},
        { stroke: seriesColors[0], width: 1.5, fill: seriesColors[0] + "14" },
        { stroke: seriesColors[1], width: 1.5, fill: seriesColors[1] + "14" },
      ],
    };
    plot.current = new uPlot(opts, [[], [], []], el);
    const ro = new ResizeObserver(() => plot.current?.setSize({ width: el.clientWidth, height }));
    ro.observe(el);
    return () => {
      ro.disconnect();
      plot.current?.destroy();
      plot.current = null;
    };
  }, [height, locale]);

  useEffect(() => {
    const p = plot.current;
    if (!p) return;
    const last = points.length ? points[points.length - 1].t : Date.now();
    // The x axis always spans the whole window, so the line scrolls in from the right.
    p.setData([points.map((x) => x.t / 1000), points.map((x) => x.inBps), points.map((x) => x.outBps)], false);
    p.setScale("x", { min: (last - WINDOW_MS) / 1000, max: last / 1000 });
  }, [points]);

  const now = points[points.length - 1];
  return (
    <figure className="chart chart-live">
      <ul className="chart-legend">
        <li>
          <span className="chart-key" style={{ background: seriesColors[0] }} />
          {t("chart.in")}
          <strong className="num">{now ? fmtBps(now.inBps) : "—"}</strong>
        </li>
        <li>
          <span className="chart-key" style={{ background: seriesColors[1] }} />
          {t("chart.out")}
          <strong className="num">{now ? fmtBps(now.outBps) : "—"}</strong>
        </li>
      </ul>
      <div ref={box} className="chart-plot" />
      <LiveNote state={state} retry={retry} waiting={!now} portDown={oper === 2} onResume={() => {
        setRun((n) => n + 1);
        setState({ kind: "running" });
      }} />
    </figure>
  );
}

function LiveNote({ state, retry, waiting, portDown, onResume }: {
  state: State; retry: string; waiting: boolean; portDown: boolean; onResume: () => void;
}) {
  const { t } = useI18n();
  let text = "";
  if (state.kind === "stopped") text = t("live.stopped", { error: state.error });
  else if (state.kind === "paused") text = state.why === "timeout" ? t("live.paused") : t("live.hidden");
  else if (retry) text = t("live.retrying", { error: retry });
  else if (portDown) text = t("live.portDown");
  else if (waiting) text = t("live.waiting");
  return (
    <p className="live-note muted small" role="status">
      {text || "\u00a0"}
      {state.kind === "paused" && state.why === "timeout" && (
        <button type="button" className="linkish" onClick={onResume}>
          {t("live.resume")}
        </button>
      )}
    </p>
  );
}

/** LiveToggle switches a traffic card between its history chart and live traffic. */
export function LiveToggle({ on, onChange }: { on: boolean; onChange: (on: boolean) => void }) {
  const { t } = useI18n();
  return (
    <button type="button" className={`live-toggle${on ? " on" : ""}`} aria-pressed={on} title={t("live.toggleHint")} onClick={() => onChange(!on)}>
      <span className="live-dot" aria-hidden />
      {t("live.toggle")}
    </button>
  );
}
