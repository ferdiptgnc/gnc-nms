// SNMP walk from the device page (staff only): read a subtree live and start
// a poller from any row of it.
import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { api, qs, type WalkResult } from "../api";
import { useI18n } from "../i18n";
import { IconX } from "./icons";
import { ErrorNote, Field, Panel, Tooltip } from "./ui";

export function WalkPanel({ deviceId, onClose }: { deviceId: number; onClose: () => void }) {
  const { t } = useI18n();
  const nav = useNavigate();
  const [oid, setOid] = useState("");
  const [maxRows, setMaxRows] = useState(1000);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [res, setRes] = useState<WalkResult | null>(null);

  const run = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      setRes(await api.post<WalkResult>(`/devices/${deviceId}/snmp/walk`, { oid: oid.trim(), max_rows: maxRows }));
    } catch (x) {
      setErr(x);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="walk">
      <Panel
        title={t("wk.title")}
        actions={
          <Tooltip label={t("common.close")}>
            <button type="button" className="icon-btn" aria-label={t("common.close")} onClick={onClose}>
              <IconX size={18} />
            </button>
          </Tooltip>
        }
      >
      <form className="walk-form" onSubmit={run}>
        <Field label={t("wk.oid")} help={t("wk.oidHelp")} required>
          {(id) => <input id={id} className="mono" required value={oid} onChange={(e) => setOid(e.target.value)} />}
        </Field>
        <Field label={t("wk.maxRows")}>
          {(id) => <input id={id} type="number" min={1} max={5000} value={maxRows} onChange={(e) => setMaxRows(Number(e.target.value))} />}
        </Field>
        <button className="btn btn-primary" disabled={busy}>
          {busy ? t("wk.running") : t("wk.run")}
        </button>
      </form>
      <ErrorNote error={err} />
      {res && (
        <>
          <p className="muted small" aria-live="polite">
            {t("po.testRows", { n: res.rows.length, ms: res.duration_ms })}
            {res.truncated && ` ${t("wk.truncated")}`}
          </p>
          {res.rows.length > 0 && (
            <div className="table-wrap walk-rows">
              <table className="table">
                <thead>
                  <tr>
                    <th>{t("wk.colOid")}</th>
                    <th>{t("wk.colName")}</th>
                    <th>{t("wk.colType")}</th>
                    <th>{t("wk.colValue")}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {res.rows.map((r) => (
                    <tr key={r.oid}>
                      <td className="mono">{r.oid}</td>
                      <td className="mono">{r.name}</td>
                      <td>{r.type}</td>
                      <td className="walk-value">{r.value}</td>
                      <td className="r nowrap">
                        <button type="button" className="btn btn-small btn-quiet" onClick={() => nav(`/pollers${qs({ new: 1, oid: r.oid, name: r.name || undefined })}`)}>
                          {t("wk.makePoller")}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
      </Panel>
    </div>
  );
}
