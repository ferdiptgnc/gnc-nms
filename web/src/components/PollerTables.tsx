// The Tabel tab of a device: the latest rows of each custom poller that
// runs on it. Hidden fields never reach this view (the API drops them).
import type { PollerRowsView } from "../api";
import { useI18n } from "../i18n";
import { fmtAgo, fmtNum } from "../format";

export function PollerTables({ views, staff }: { views: PollerRowsView[]; staff: boolean }) {
  const { t } = useI18n();
  return (
    <div className="ptables">
      {views.map((v) => {
        const numbered = v.kind === "table" && !v.label;
        return (
          <section key={v.key} className="panel ptable">
            <header className="ptable-head">
              <h3>{v.name}</h3>
              <span className="muted small">{v.updated_at ? t("pt.updated", { v: fmtAgo(v.updated_at, t) }) : t("pt.never")}</span>
              {v.limited && (
                <span className="tag tag-warn" title={t("pt.limitedHelp")}>
                  {t("pt.limited")}
                </span>
              )}
            </header>
            {staff && v.error && <p className="field-err">{t("pt.error", { v: v.error })}</p>}
            {v.rows.length === 0 ? (
              <p className="muted">{t("pt.empty")}</p>
            ) : (
              <div className="table-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      {numbered && <th>{t("po.row")}</th>}
                      {v.fields.map((f) => (
                        <th key={f.name} className={isNum(f.type) ? "r" : undefined}>
                          {f.name}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {v.rows.map((r) => (
                      <tr key={r.idx}>
                        {numbered && <td className="mono">{r.idx}</td>}
                        {v.fields.map((f) => (
                          <td key={f.name} className={isNum(f.type) ? "r num" : f.name === v.label ? "strong" : undefined}>
                            {show(r.values[f.name], f.unit)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        );
      })}
    </div>
  );
}

const isNum = (type: string) => type === "gauge" || type === "counter" || type === "timeticks" || type === "seconds";

function show(v: unknown, unit: string): string {
  if (v === undefined || v === null) return "";
  if (typeof v === "number") return unit ? `${fmtNum(v)} ${unit}` : fmtNum(v);
  return String(v);
}
