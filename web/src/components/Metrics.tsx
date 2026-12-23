// The device graphs: a list of metrics with their latest value and a
// sparkline, and one wide chart of the metric picked from that list.
import { api, qs, type Series } from "../api";
import { useAsync } from "../hooks";
import { useI18n } from "../i18n";
import { Chart, SPAN, metricFormat, type RangeKey } from "./Chart";
import { peakSeries, sparkPath } from "./chartData";
import type { Marks } from "./chartMarks";
import type { MetricItem } from "./pollerData";

const SPARK_W = 120;
const SPARK_H = 22;

export function Metrics({ deviceId, items, range, picked, onPick, mark }: {
  deviceId: number; items: MetricItem[]; range: RangeKey; picked: string; onPick: (id: string) => void;
  /** The marks of a chart of the given kind. */
  mark: (kind: string) => (from: number, to: number) => Marks;
}) {
  const { t } = useI18n();
  const on = items.find((x) => x.id === picked) ?? items[0];
  return (
    <div className="graphs">
      <ul className="metrics" aria-label={t("det.tab.graphs")}>
        {items.map((m) => (
          <li key={m.id}>
            <MetricRow deviceId={deviceId} item={m} range={range} on={m.id === on?.id} onPick={() => onPick(m.id)} />
          </li>
        ))}
      </ul>
      {on && <Chart key={on.id} deviceId={deviceId} kind={on.params.kind} params={on.params} unit={on.unit} legend={on.series} range={range} title={on.label} height={300} mark={mark(on.params.kind)} />}
    </div>
  );
}

function MetricRow({ deviceId, item, range, on, onPick }: { deviceId: number; item: MetricItem; range: RangeKey; on: boolean; onPick: () => void }) {
  const query = qs({ ...item.params, range });
  const data = useAsync(() => api.get<Series[]>(`/devices/${deviceId}/graph${query}`), [deviceId, query]);
  const points = peakSeries(data.data ?? []);
  const last = points.length ? points[points.length - 1][1] : null;
  const now = Math.floor(Date.now() / 1000);
  const fmt = metricFormat(item.params.kind, item.unit);
  return (
    <button type="button" className={on ? "metric on" : "metric"} aria-pressed={on} onClick={onPick}>
      <span className="metric-name">{item.label}</span>
      <span className="metric-value num">{last == null ? "—" : fmt(last)}</span>
      <svg className="spark" viewBox={`0 0 ${SPARK_W} ${SPARK_H}`} preserveAspectRatio="none" aria-hidden="true">
        <path d={sparkPath(points, SPARK_W, SPARK_H, [now - SPAN[range], now])} vectorEffect="non-scaling-stroke" />
      </svg>
    </button>
  );
}
