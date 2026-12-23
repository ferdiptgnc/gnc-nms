import { useI18n } from "../i18n";
import { sparkModel } from "../pages/forecastData";
import { fmtTarget } from "../pages/reportData";

const W = 120;
const H = 36;

/** ForecastSpark draws the 30 daily values, their projection and the threshold. CSS may resize it. */
export function ForecastSpark({ points, slope, intercept, threshold }: { points: (number | null)[]; slope: number; intercept: number; threshold: number }) {
  const { t } = useI18n();
  const m = sparkModel(points, slope, intercept, threshold, W, H);
  return (
    <svg className="fc-spark" width={W} height={H} viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={t("fc.spark", { threshold: fmtTarget(threshold) })}>
      <path className="fc-limit" d={`M0 ${m.thresholdY}H${W}`} />
      <path className="fc-actual" d={m.line} />
      <path className="fc-dot" d={m.dots} />
      <path className="fc-ahead" d={m.projection} />
    </svg>
  );
}
