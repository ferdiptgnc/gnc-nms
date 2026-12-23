// One bar per day of a month, coloured by the day's state.
import { useState, type KeyboardEvent } from "react";
import type { Day } from "../api";
import { useI18n } from "../i18n";
import { dayClass, dayLabel } from "../pages/reportData";
import { Tooltip } from "./ui";

/**
 * DayBars is one tab stop: the arrow keys, Home and End move between the days,
 * and the focused or hovered day shows its figures. `label` names the group, and
 * `target` is what the days are judged against.
 */
export function DayBars({ days, compact, label, target }: { days: Day[]; compact?: boolean; label?: string; target?: number }) {
  const { t, locale } = useI18n();
  const [at, setAt] = useState(0);
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const last = days.length - 1;
    const next =
      e.key === "ArrowLeft" ? Math.max(0, at - 1) : e.key === "ArrowRight" ? Math.min(last, at + 1) : e.key === "Home" ? 0 : e.key === "End" ? last : null;
    if (next === null) return;
    e.preventDefault();
    setAt(next);
    e.currentTarget.querySelectorAll<HTMLElement>(".daybar-slot")[next]?.focus();
  };
  return (
    <div className={compact ? "daybars daybars-compact" : "daybars"} role="group" aria-label={label} onKeyDown={onKey}>
      {days.map((d, i) => {
        const text = dayLabel(d, t, locale, target);
        return (
          <Tooltip key={d.date} label={text} above>
            <span className="daybar-slot" role="img" aria-label={text} tabIndex={i === at ? 0 : -1} onFocus={() => setAt(i)}>
              <span className={`daybar daybar-${dayClass(d.state)}`} />
            </span>
          </Tooltip>
        );
      })}
    </div>
  );
}
