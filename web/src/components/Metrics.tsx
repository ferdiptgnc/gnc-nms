// The device graphs: a list of metrics with their latest value and a
// sparkline, and one wide chart of the metric picked from that list.
import { api, qs, type Series } from "../api";
import { useAsync } from "../hooks";
import { useI18n, type Key } from "../i18n";
import { fmtNum } from "../format";
import { Chart, SPAN, kindFormat, type RangeKey } from "./Chart";
import { peakSeries, sparkPath } from "./chartData";

const SPARK_W = 120;
const SPARK_H = 22;

export function Metrics({ deviceId, kinds, range, picked, onPick }: { deviceId: number; kinds: string[]; range: RangeKey; picked: string; onPick: (k: string) => void }) {
  const { t } = useI18n();
  return (
    <div className="graphs">
      <ul className="metrics" aria-label={t("det.tab.graphs")}>
        {kinds.map((k) => (
          <li key={k}>
            <MetricRow deviceId={deviceId} kind={k} range={range} on={k === picked} onPick={() => onPick(k)} />
          </li>
        ))}
      </ul>
      <Chart deviceId={deviceId} kind={picked} range={range} title={t(`chart.${picked}` as Key)} height={300} />
    </div>
  );
}

function MetricRow({ deviceId, kind, range, on, onPick }: { deviceId: number; kind: string; range: RangeKey; on: boolean; onPick: () => void }) {
  const { t } = useI18n();
  const data = useAsync(() => api.get<Series[]>(`/devices/${deviceId}/graph${qs({ kind, range })}`), [deviceId, kind, range]);
  const points = peakSeries(data.data ?? []);
  const last = points.length ? points[points.length - 1][1] : null;
  const now = Math.floor(Date.now() / 1000);
  const fmt = kindFormat[kind] ?? ((v: number) => fmtNum(v));
  return (
    <button type="button" className={on ? "metric on" : "metric"} aria-pressed={on} onClick={onPick}>
      <span className="metric-name">{t(`chart.${kind}` as Key)}</span>
      <span className="metric-value num">{last == null ? "—" : fmt(last)}</span>
      <svg className="spark" viewBox={`0 0 ${SPARK_W} ${SPARK_H}`} preserveAspectRatio="none" aria-hidden="true">
        <path d={sparkPath(points, SPARK_W, SPARK_H, [now - SPAN[range], now])} vectorEffect="non-scaling-stroke" />
      </svg>
    </button>
  );
}
