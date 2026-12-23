// The pieces that every view of availability shares: the judged figure and the
// legend of the day bars.
import type { Day } from "../api";
import { useI18n } from "../i18n";
import { fmtPct } from "../pages/reportData";
import { IconAlertTriangle } from "./icons";

/** The achieved figure; below target it says so by icon, colour and hidden words. */
export function Achieved({ value, target, spoken = true }: { value: number | null; target: number; spoken?: boolean }) {
  const { t } = useI18n();
  if (value === null || value >= target) return <>{fmtPct(value, target)}</>;
  return (
    <span className="report-below">
      <IconAlertTriangle />
      {fmtPct(value, target)}
      {/* Not where the words are written out beside the figure. */}
      {spoken && <span className="sr-only">{t("rep.belowTarget")}</span>}
    </span>
  );
}

export function DayLegend() {
  const { t } = useI18n();
  return (
    <ul className="report-legend">
      {(["ok", "minor", "breach", "none"] satisfies Day["state"][]).map((s) => (
        <li key={s}>
          <span className="daybar-slot" aria-hidden="true">
            <span className={`daybar daybar-${s}`} />
          </span>
          {t(`rep.legend.${s}`)}
        </li>
      ))}
    </ul>
  );
}
