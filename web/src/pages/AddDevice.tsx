import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, qs, type Credential, type Device, type DiscoveryJob } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtTime } from "../format";
import { DeviceForm, emptyDevice } from "../components/DeviceForm";
import { Empty, ErrorNote, Field, PageHead, Tabs, TenantSelect, useToast } from "../components/ui";

type Mode = "single" | "discovery";

export function AddDevice() {
  const { t } = useI18n();
  const nav = useNavigate();
  const toast = useToast();
  const { tenant } = useSession();
  const [mode, setMode] = useState<Mode>("single");
  return (
    <div className="narrow">
      <Link to="/devices" className="back">
        {t("det.back")}
      </Link>
      <PageHead title={t("add.title")} />
      <Tabs<Mode>
        value={mode}
        onChange={setMode}
        items={[
          { id: "single", label: t("add.single") },
          { id: "discovery", label: t("add.discovery") },
        ]}
      />
      {mode === "single" ? (
        <section className="panel">
          <DeviceForm
            initial={emptyDevice(tenant)}
            submitLabel={t("add.submit")}
            onSubmit={async (v) => {
              const d = await api.post<Device>("/devices", v);
              toast(t("common.saved"));
              nav(`/devices/${d.id}`);
            }}
          />
        </section>
      ) : (
        <Discovery />
      )}
    </div>
  );
}

function Discovery() {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { isStaff, tenants, tenant: picked, scope } = useSession();
  const [tenant, setTenant] = useState(picked);
  const [cidr, setCidr] = useState("");
  const [chosen, setChosen] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const creds = useAsync(() => (tenant ? api.get<Credential[]>(`/credentials${qs({ tenant })}`) : Promise.resolve([])), [tenant]);
  const jobs = useAsync(() => api.get<DiscoveryJob[]>(`/discovery${qs(scope)}`), [scope]);
  const running = (jobs.data ?? []).some((j) => j.status === "pending" || j.status === "running");
  useInterval(() => running && jobs.reload(), 3000);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      await api.post("/discovery", { tenant_id: tenant, cidr: cidr.trim(), credential_ids: chosen });
      toast(t("add.started"));
      setCidr("");
      jobs.reload();
    } catch (x) {
      setErr(x);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <section className="panel">
        <form className="form" onSubmit={submit}>
          <div className="form-grid">
            {isStaff && (
              <Field label={t("common.tenant")} wide>
                {(id) => (
                  <TenantSelect
                    id={id}
                    value={tenant}
                    tenants={tenants}
                    onChange={(x) => {
                      setTenant(x);
                      setChosen([]);
                    }}
                  />
                )}
              </Field>
            )}
            <Field label={t("add.cidr")} help={t("add.cidrHelp")} wide>
              {(id) => <input id={id} className="mono" required value={cidr} onChange={(e) => setCidr(e.target.value)} placeholder="10.10.0.0/24" autoComplete="off" />}
            </Field>
            <fieldset className="field-wide checks">
              <legend>{t("add.creds")}</legend>
              {(creds.data ?? []).length === 0 ? (
                <p className="muted">
                  {t("add.needCredential")} <Link to="/credentials">{t("cr.add")}</Link>
                </p>
              ) : (
                (creds.data ?? []).map((c) => (
                  <label key={c.id} className="check">
                    <input
                      type="checkbox"
                      checked={chosen.includes(c.id)}
                      onChange={(e) => setChosen(e.target.checked ? [...chosen, c.id] : chosen.filter((x) => x !== c.id))}
                    />
                    {c.name} (v{c.version})
                  </label>
                ))
              )}
              <small>{t("add.credsHelp")}</small>
            </fieldset>
          </div>
          <ErrorNote error={err} />
          <div className="form-actions">
            <button className="btn btn-primary" disabled={busy || !tenant || chosen.length === 0}>
              {t("add.start")}
            </button>
          </div>
        </form>
      </section>
      <section className="panel">
        <h2>{t("add.jobs")}</h2>
        {(jobs.data ?? []).length === 0 ? (
          <Empty>{t("add.noJobs")}</Empty>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>{t("add.cidr")}</th>
                {isStaff && <th>{t("common.tenant")}</th>}
                <th>{t("col.state")}</th>
                <th>{t("col.value")}</th>
                <th>{t("col.time")}</th>
              </tr>
            </thead>
            <tbody>
              {(jobs.data ?? []).map((j) => (
                <tr key={j.id}>
                  <td className="num">{j.cidr}</td>
                  {isStaff && <td>{tenants.find((x) => x.id === j.tenant_id)?.name ?? j.tenant_id}</td>}
                  <td>
                    <span className={`job job-${j.status}`}>{t(`job.${j.status}` as Key)}</span>
                    {j.error && <span className="sub">{j.error}</span>}
                  </td>
                  <td>{t("add.result", { found: j.found, created: j.created })}</td>
                  <td>{fmtTime(j.created_at, locale)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </>
  );
}
