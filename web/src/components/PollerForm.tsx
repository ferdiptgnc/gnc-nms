import { useState, type FormEvent } from "react";
import { ApiError, api, qs, type Device, type Poller, type TestResult } from "../api";
import { useAsync } from "../hooks";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { ErrorNote, Field, errText } from "./ui";
import { FIELD_TYPES, LIMITS, emptyDraft, emptyField, fieldError, hideField, pollerAccess, toPayload, type FieldDraft, type PollerDraft } from "./pollerData";

const NUMERIC_OID = /^\.?\d+(\.\d+)*$/;
const GRAPHABLE = new Set(["gauge", "counter"]);

/** PollerForm edits one poller in place of the list. A built-in poller is shown read-only. */
export function PollerForm({ poller, initial, onClose, onSaved, onCopy }: {
  poller?: Poller; initial: PollerDraft; onClose: () => void; onSaved: (p: Poller) => void; onCopy?: (p: Poller) => void;
}) {
  const { t } = useI18n();
  const { me, scope, tenants } = useSession();
  const admin = me?.user.role === "platform_admin";
  const access = poller ? pollerAccess(poller) : null;
  const readOnly = !!access && !access.edit;
  const [v, setV] = useState(initial);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const devices = useAsync(() => api.get<Device[]>(`/devices${qs(scope)}`), [scope]);
  const table = v.kind === "table";

  const set = <K extends keyof PollerDraft>(k: K, x: PollerDraft[K]) => setV((o) => ({ ...o, [k]: x }));
  const setScope = <K extends keyof PollerDraft["scope"]>(k: K, x: PollerDraft["scope"][K]) => setV((o) => ({ ...o, scope: { ...o.scope, [k]: x } }));
  const setField = (i: number, patch: Partial<FieldDraft>) =>
    setV((o) => ({ ...o, fields: o.fields.map((f, j) => (j === i ? { ...f, ...patch } : f)) }));
  const fe = (path: string) => fieldError(errors, path);

  // resolve turns a MIB name into its numeric OID; numbers pass through.
  const resolve = async (text: string): Promise<{ oid: string; name: string } | null> => {
    const q = text.trim();
    if (!q || NUMERIC_OID.test(q)) return null;
    try {
      return await api.get<{ oid: string; name: string }>(`/mibs/resolve${qs({ q })}`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) return { oid: "", name: q };
      throw e;
    }
  };

  const resolveTable = async () => {
    const r = await resolve(v.table).catch(() => null);
    if (!r) return;
    if (r.oid) set("table", r.oid);
    setErrors((o) => ({ ...o, "definition.table": r.oid ? "" : t("po.resolveFail", { name: r.name }) }));
  };

  const resolveField = async (i: number) => {
    const f = v.fields[i];
    const r = await resolve(f.oid).catch(() => null);
    if (!r) return;
    const path = `definition.fields[${i}].oid`;
    if (!r.oid) {
      setErrors((o) => ({ ...o, [path]: t("po.resolveFail", { name: r.name }) }));
      return;
    }
    // A column name resolves to a full OID; inside a table it is kept relative to the entry.
    const entry = v.table.trim().replace(/^\.?/, ".");
    const oid = table && r.oid.startsWith(entry + ".") ? r.oid.slice(entry.length) : r.oid;
    setField(i, { oid, mib: r.name });
    setErrors((o) => ({ ...o, [path]: "" }));
  };

  const payload = () => {
    const p = toPayload(v);
    // feeds_clients has no control here yet; keep what the stored poller has.
    if (table && poller?.definition.feeds_clients && p.definition) p.definition.feeds_clients = poller.definition.feeds_clients;
    return p;
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    setErrors({});
    try {
      const out = poller ? await api.patch<Poller>(`/pollers/${poller.id}`, payload()) : await api.post<Poller>("/pollers", payload());
      onSaved(out);
    } catch (x) {
      if (x instanceof ApiError && x.fields) setErrors(x.fields);
      setErr(x);
      setBusy(false);
    }
  };

  const title = access?.locked === "builtin" ? t("po.viewBuiltin") : readOnly ? t("po.viewLocked") : poller ? t("po.edit") : t("po.add");

  return (
    <div className="pf">
      <button type="button" className="linkish back" onClick={onClose}>
        {t("po.back")}
      </button>
      <form className="form" onSubmit={submit}>
        <section className="panel">
          <h2>{title}</h2>
          {access?.locked && <p className="note">{t(access.locked === "builtin" ? "po.builtinNote" : "po.scopeNote")}</p>}
          <fieldset className="pf-set" disabled={readOnly}>
            <div className="form-grid">
              <Field label={t("common.name")}>
                {(id) => (
                  <>
                    <input id={id} required value={v.name} onChange={(e) => set("name", e.target.value)} aria-invalid={!!fe("name")} />
                    <FieldErr text={fe("name")} />
                  </>
                )}
              </Field>
              <Field label={t("po.key")} help={t("po.keyHelp")}>
                {(id) => (
                  <>
                    <input id={id} className="mono" required value={v.key} onChange={(e) => set("key", e.target.value)} aria-invalid={!!fe("key")} />
                    <FieldErr text={fe("key")} />
                  </>
                )}
              </Field>
              <div className="field">
                <span className="pf-cap" id="pf-kind">{t("po.kind")}</span>
                <div className="seg" role="radiogroup" aria-labelledby="pf-kind">
                  {(["scalar", "table"] as const).map((k) => (
                    <button
                      key={k}
                      type="button"
                      role="radio"
                      aria-checked={v.kind === k}
                      className={v.kind === k ? "on" : undefined}
                      onClick={() => setV((o) => ({ ...o, kind: k, interval_seconds: o.interval_seconds === emptyDraft(o.kind).interval_seconds ? emptyDraft(k).interval_seconds : o.interval_seconds }))}
                    >
                      {t(k === "table" ? "po.kindTable" : "po.kindScalar")}
                    </button>
                  ))}
                </div>
                <FieldErr text={fe("kind")} />
              </div>
              <Field label={t("po.interval")}>
                {(id) => (
                  <>
                    <input id={id} type="number" min={LIMITS.intervalMin} max={LIMITS.intervalMax} required value={v.interval_seconds} onChange={(e) => set("interval_seconds", Number(e.target.value))} />
                    <FieldErr text={fe("interval_seconds")} />
                  </>
                )}
              </Field>
              {table && (
                <>
                  <Field label={t("po.table")} help={t("po.tableHelp")} wide>
                    {(id) => (
                      <>
                        <input id={id} className="mono" required value={v.table} onChange={(e) => set("table", e.target.value)} onBlur={() => void resolveTable()} aria-invalid={!!fe("definition.table")} />
                        <FieldErr text={fe("definition.table")} />
                      </>
                    )}
                  </Field>
                  <Field label={t("po.maxRows")}>
                    {(id) => (
                      <>
                        <input id={id} type="number" min={1} max={LIMITS.maxRows} value={v.max_rows} onChange={(e) => set("max_rows", Number(e.target.value))} />
                        <FieldErr text={fe("definition.max_rows")} />
                      </>
                    )}
                  </Field>
                  <div className="field">
                    <label className="check pf-inline">
                      <input type="checkbox" checked={v.count} onChange={(e) => set("count", e.target.checked)} />
                      {t("po.count")}
                    </label>
                    <small>{t("po.countHelp")}</small>
                  </div>
                </>
              )}
            </div>
          </fieldset>
        </section>

        <section className="panel">
          <h2>{t("po.fields")}</h2>
          <FieldErr text={fe("definition.fields") || fe("definition.graph") || fe("definition.label")} />
          <fieldset className="pf-set" disabled={readOnly}>
            {table && (
              <div className="pf-label" role="radiogroup" aria-label={t("po.label")}>
                <span className="pf-cap">{t("po.label")}</span>
                <label className="check">
                  <input type="radio" name="pf-label" checked={!v.label} onChange={() => set("label", "")} />
                  {t("po.labelNone")}
                </label>
                {v.fields.filter((f) => f.name.trim() && !f.formula.trim() && !f.hidden).map((f) => (
                  <label key={f.name} className="check">
                    <input type="radio" name="pf-label" checked={v.label === f.name.trim()} onChange={() => set("label", f.name.trim())} />
                    <span className="mono">{f.name.trim()}</span>
                  </label>
                ))}
              </div>
            )}
            {v.fields.map((f, i) => {
              const at = `definition.fields[${i}]`;
              const formula = !!f.formula.trim();
              return (
                <div className="pf-field" key={i}>
                  <Field label={t("po.fieldName")}>
                    {(id) => (
                      <>
                        <input id={id} className="mono" required value={f.name} onChange={(e) => setField(i, { name: e.target.value })} aria-invalid={!!fe(`${at}.name`)} />
                        <FieldErr text={fe(`${at}.name`)} />
                      </>
                    )}
                  </Field>
                  <Field label={t("po.fieldType")}>
                    {(id) => (
                      <>
                        <select id={id} value={f.type} onChange={(e) => setField(i, { type: e.target.value as FieldDraft["type"], graph: f.graph && GRAPHABLE.has(e.target.value) })}>
                          {FIELD_TYPES.map((x) => (
                            <option key={x} value={x}>
                              {x}
                            </option>
                          ))}
                        </select>
                        <FieldErr text={fe(`${at}.type`)} />
                      </>
                    )}
                  </Field>
                  <Field label={t("po.fieldOid")} help={table ? t("po.fieldOidHelpTable") : undefined}>
                    {(id) => (
                      <>
                        <input
                          id={id}
                          className="mono"
                          value={formula ? "" : f.oid}
                          disabled={formula}
                          onChange={(e) => setField(i, { oid: e.target.value, mib: "" })}
                          onBlur={() => void resolveField(i)}
                          aria-invalid={!!fe(`${at}.oid`)}
                        />
                        <FieldErr text={fe(`${at}.oid`)} />
                      </>
                    )}
                  </Field>
                  {table && (
                    <Field label={t("po.fieldIndex")} help={t("po.fieldIndexHelp")}>
                      {(id) => (
                        <>
                          <input id={id} className="mono" value={f.index} onChange={(e) => setField(i, { index: e.target.value })} aria-invalid={!!fe(`${at}.index`)} />
                          <FieldErr text={fe(`${at}.index`)} />
                        </>
                      )}
                    </Field>
                  )}
                  <Field label={t("po.fieldUnit")}>
                    {(id) => <input id={id} value={f.unit} onChange={(e) => setField(i, { unit: e.target.value })} />}
                  </Field>
                  <Field label={t("po.fieldFormula")} help={t("po.fieldFormulaHelp")} wide>
                    {(id) => (
                      <>
                        <input id={id} className="mono" value={f.formula} onChange={(e) => setField(i, { formula: e.target.value })} aria-invalid={!!fe(`${at}.formula`)} />
                        <FieldErr text={fe(`${at}.formula`)} />
                      </>
                    )}
                  </Field>
                  {f.type === "enum" && (
                    <Field label={t("po.fieldEnum")} help={t("po.fieldEnumHelp")} wide>
                      {(id) => (
                        <>
                          <textarea id={id} rows={3} value={f.enumText} onChange={(e) => setField(i, { enumText: e.target.value })} />
                          <FieldErr text={fe(`${at}.enum`)} />
                        </>
                      )}
                    </Field>
                  )}
                  <div className="pf-flags field-wide">
                    {GRAPHABLE.has(f.type) && !f.hidden && (
                      <label className="check">
                        <input type="checkbox" checked={f.graph} onChange={(e) => setField(i, { graph: e.target.checked })} />
                        {t("po.fieldGraph")}
                      </label>
                    )}
                    <label className="check">
                      <input type="checkbox" checked={f.hidden} onChange={(e) => { const hidden = e.target.checked; setV((o) => hideField(o, i, hidden)); }} />
                      {t("po.fieldHidden")}
                    </label>
                    {v.fields.length > 1 && (
                      <button
                        type="button"
                        className="btn btn-small btn-quiet danger"
                        onClick={() => setV((o) => ({ ...o, fields: o.fields.filter((_, j) => j !== i), label: o.label === f.name.trim() ? "" : o.label }))}
                      >
                        {t("po.removeField", { name: f.name.trim() || String(i + 1) })}
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
            <button type="button" className="btn btn-small" onClick={() => set("fields", [...v.fields, emptyField()])}>
              {t("po.addField")}
            </button>
          </fieldset>
        </section>

        <section className="panel">
          <h2>{t("po.assigned")}</h2>
          <fieldset className="pf-set" disabled={readOnly}>
            {admin ? (
              <div className="form-grid">
                <label className="check field-wide">
                  <input type="checkbox" checked={v.scope.all} onChange={(e) => setScope("all", e.target.checked)} />
                  {t("po.scopeAll")}
                </label>
                <Field label={t("po.vendors")} help={t("po.vendorsHelp")}>
                  {(id) => <input id={id} value={v.scope.vendors} onChange={(e) => setScope("vendors", e.target.value)} />}
                </Field>
                <Field label={t("po.models")} help={t("po.modelsHelp")}>
                  {(id) => (
                    <>
                      <input id={id} value={v.scope.models} onChange={(e) => setScope("models", e.target.value)} />
                      <FieldErr text={fe("scope.models")} />
                    </>
                  )}
                </Field>
                <Field label={t("po.os")} help={t("po.osHelp")}>
                  {(id) => (
                    <>
                      <input id={id} value={v.scope.os} onChange={(e) => setScope("os", e.target.value)} />
                      <FieldErr text={fe("scope.os")} />
                    </>
                  )}
                </Field>
                <Field label={t("po.tags")} wide>
                  {(id) => <input id={id} value={v.scope.tags} onChange={(e) => setScope("tags", e.target.value)} />}
                </Field>
              </div>
            ) : (
              <p className="note">{t("po.nocScope")}</p>
            )}
            <DevicePicker devices={devices.data ?? []} value={v.scope.device_ids} onChange={(ids) => setScope("device_ids", ids)} />
            {admin && tenants.length > 0 && (
              <fieldset className="checks">
                <legend>{t("po.excludeTenants")}</legend>
                <div className="pick-list">
                  {tenants.map((x) => (
                    <label key={x.id} className="check">
                      <input
                        type="checkbox"
                        checked={v.scope.exclude_tenants.includes(x.id)}
                        onChange={(e) => setScope("exclude_tenants", e.target.checked ? [...v.scope.exclude_tenants, x.id] : v.scope.exclude_tenants.filter((y) => y !== x.id))}
                      />
                      {x.name}
                    </label>
                  ))}
                </div>
              </fieldset>
            )}
          </fieldset>
        </section>

        <TestPanel draft={v} devices={devices.data ?? []} />

        <ErrorNote error={err} />
        <div className="form-actions">
          <button type="button" className="btn btn-quiet" onClick={onClose}>
            {readOnly ? t("common.close") : t("common.cancel")}
          </button>
          {readOnly
            ? poller && onCopy && (
                <button type="button" className="btn btn-primary" onClick={() => onCopy(poller)}>
                  {t("po.copy")}
                </button>
              )
            : (
                <button className="btn btn-primary" disabled={busy}>
                  {t("common.save")}
                </button>
              )}
        </div>
      </form>
    </div>
  );
}

function FieldErr({ text }: { text?: string }) {
  return text ? <small className="field-err">{text}</small> : null;
}

function DevicePicker({ devices, value, onChange }: { devices: Device[]; value: number[]; onChange: (ids: number[]) => void }) {
  const { t } = useI18n();
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  // Picked devices stay listed while a search narrows the rest.
  const shown = devices.filter((d) => value.includes(d.id) || !needle || `${d.hostname} ${d.ip} ${d.tenant_name}`.toLowerCase().includes(needle));
  return (
    <fieldset className="checks">
      <legend>{t("po.devices")}</legend>
      <input type="search" value={q} placeholder={t("po.devicesFilter")} aria-label={t("po.devicesFilter")} onChange={(e) => setQ(e.target.value)} />
      <div className="pick-list">
        {shown.map((d) => (
          <label key={d.id} className="check">
            <input type="checkbox" checked={value.includes(d.id)} onChange={(e) => onChange(e.target.checked ? [...value, d.id] : value.filter((x) => x !== d.id))} />
            <span>
              {d.hostname} <span className="muted">{d.tenant_name}</span>
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}

function TestPanel({ draft, devices }: { draft: PollerDraft; devices: Device[] }) {
  const { t } = useI18n();
  const [deviceId, setDeviceId] = useState(0);
  const [busy, setBusy] = useState(false);
  const [res, setRes] = useState<TestResult | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const shown = draft.fields.filter((f) => f.name.trim());

  const run = async () => {
    setBusy(true);
    setErr(null);
    setRes(null);
    const p = toPayload(draft);
    try {
      setRes(await api.post<TestResult>("/pollers/test", { kind: p.kind, definition: p.definition, device_id: deviceId }));
    } catch (e) {
      setErr(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="panel">
      <h2>{t("po.test")}</h2>
      <div className="pf-test">
        <Field label={t("po.testPick")}>
          {(id) => (
            <select id={id} value={deviceId || ""} onChange={(e) => setDeviceId(Number(e.target.value))}>
              <option value="" disabled>
                {t("po.testPick")}
              </option>
              {devices.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.hostname} ({d.tenant_name})
                </option>
              ))}
            </select>
          )}
        </Field>
        <button type="button" className="btn" disabled={!deviceId || busy} onClick={() => void run()}>
          {t("po.testRun")}
        </button>
      </div>
      {err ? <p className="note note-err" role="alert">{errText(err, t)}</p> : null}
      {res && (
        <div className="pf-result" aria-live="polite">
          <p className="muted small">
            {t("po.testRows", { n: res.rows.length, ms: res.duration_ms })}
            {res.truncated && ` ${t("po.testTruncated")}`}
          </p>
          {Object.entries(res.errors).map(([name, msg]) => (
            <p key={name} className="field-err">
              <span className="mono">{name}</span>: {msg}
            </p>
          ))}
          {res.rows.length === 0 ? (
            <p className="muted">{t("po.testNone")}</p>
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    {draft.kind === "table" && <th>{t("po.row")}</th>}
                    {shown.map((f) => (
                      <th key={f.name} className="mono">
                        {f.name.trim()}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {res.rows.map((r) => (
                    <tr key={r.idx}>
                      {draft.kind === "table" && <td className="mono">{r.idx}</td>}
                      {shown.map((f) => (
                        <td key={f.name}>{cell(r.values[f.name.trim()], f.unit)}</td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

function cell(v: unknown, unit: string): string {
  if (v === undefined || v === null) return "";
  if (typeof v === "number") return `${Number.isInteger(v) ? v : Number(v.toFixed(4))}${unit ? ` ${unit}` : ""}`;
  return String(v);
}
