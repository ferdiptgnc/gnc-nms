// One alert with its root cause and actions, as the Ringkasan and the Alert
// page list it.
import { Link } from "react-router-dom";
import { api, type Alert } from "../api";
import { useState } from "react";
import { useI18n } from "../i18n";
import { fmtClock, fmtDuration, since } from "../format";
import { ackThen, type ActionRow } from "../pages/dashboardData";
import { IconTopologyStar3, IconUser } from "./icons";
import { Led, SevBadge, errText, useToast } from "./ui";

const SEVERITY_LED = { critical: "down", warning: "warning", info: "unknown" } as const;

/** useAck acknowledges an alert, then calls done; a refusal is shown as a toast. */
export function useAck(done: () => void) {
  const { t } = useI18n();
  const toast = useToast();
  return (a: Alert) =>
    ackThen(
      () => api.post<Alert>(`/alerts/${a.id}/ack`),
      done,
      (e) => toast(errText(e, t), "err"),
    );
}

/** The age is computed on render: the list re-renders to keep it running. */
export function AlertRow({ row, location, canAck, onAck, showDetails }: { row: ActionRow; location?: string; canAck: boolean; onAck: (a: Alert) => Promise<boolean>; showDetails?: boolean }) {
  const { t, locale } = useI18n();
  // Stays set after a success: the reload replaces the button.
  const [acking, setAcking] = useState(false);
  const a = row.alert;
  const cause = row.rootCause;
  const who = a.acked_by_name || a.acked_by_email;
  const resolved = a.state === "resolved";
  const age = fmtDuration(since(a.started_at, a.resolved_at), t);
  const at = fmtClock(a.started_at, locale);
  return (
    <li className="act">
      <h3 className="act-title">
        <Led status={resolved ? "up" : SEVERITY_LED[a.severity]} />
        <span>{a.device_name ?? a.tenant_name}</span>
        <SevBadge sev={a.severity} />
      </h3>
      <p>{row.description}</p>
      <p className="act-scope">
        {location ? `${a.tenant_name}, ${location}` : a.tenant_name}.{" "}
        {resolved && a.resolved_at ? t("al.resolvedSpan", { at, end: fmtClock(a.resolved_at, locale), age }) : t("dash.sinceAge", { at, age })}
      </p>
      {/* The body's later lines repeat the customer and the time. */}
      {/* For a device that is down, its first line says the description again. */}
      {showDetails && a.details && a.kind !== "device_down" && <p className="act-scope">{a.details.split("\n", 1)[0]}</p>}
      {cause && (
        <div className="act-cause">
          <IconTopologyStar3 />
          <div>
            <p>{t("dash.rootCause", { n: cause.held.length + cause.hidden })}</p>
            {cause.held.length > 0 && (
              <details>
                <summary>{t("dash.heldList")}</summary>
                <ul>
                  {a.held_devices.map((d) => (
                    <li key={d.id}>
                      <Link to={`/devices/${d.id}`}>{d.hostname}</Link>
                    </li>
                  ))}
                  {cause.hidden > 0 && <li>{t("dash.heldMore", { n: cause.hidden })}</li>}
                </ul>
              </details>
            )}
          </div>
        </div>
      )}
      <div className="act-foot">
        {a.device_id != null && (
          <Link className="btn btn-small" to={`/devices/${a.device_id}`}>
            {t(resolved ? "al.openDevice" : "dash.handle")}
          </Link>
        )}
        {canAck && a.state === "firing" && (
          <button
            type="button"
            className="btn btn-small"
            disabled={acking}
            onClick={async () => {
              setAcking(true);
              if (!(await onAck(a))) setAcking(false);
            }}
          >
            <IconUser />
            {t(acking ? "al.acking" : "al.ack")}
          </button>
        )}
        {a.state !== "firing" && a.acked_at && (
          <span className="act-acked">
            <IconUser />
            {t("dash.ackedAt", { who: who ?? "", at: fmtClock(a.acked_at, locale) })}
          </span>
        )}
      </div>
    </li>
  );
}
