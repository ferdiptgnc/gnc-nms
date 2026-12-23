import type { Forecast } from "../api";
import { useI18n } from "../i18n";
import { daysUntil, forecastHeadline, SOON_DAYS } from "../pages/forecastData";

/** The "when" of a forecast: red within two weeks, amber later. */
export function ForecastHeadline({ forecast, timezone }: { forecast: Forecast; timezone: string }) {
  const { t, locale } = useI18n();
  const today = new Date();
  const soon = daysUntil(forecast.crosses_at, today, timezone) <= SOON_DAYS;
  return <span className={soon ? "fc-when fc-soon" : "fc-when"}>{forecastHeadline(forecast, today, t, timezone, locale)}</span>;
}
