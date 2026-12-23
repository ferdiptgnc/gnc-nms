import { useId, useState, type FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { api, qs, type Credential, type Device, type DiscoveryJob } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { fmtTime } from "../format";
import { DeviceForm, FormFoot, FormSection, emptyDevice } from "../components/DeviceForm";
import { prefillFromQuery, scanBlockReason, type DeviceFormValue } from "../components/deviceFormData";
import { IconBuilding, IconKey, IconPlugConnected, IconRadar2, IconRouter, IconWorld } from "../components/icons";
import { Breadcrumb, ErrorNote, Field, PageHead, Panel, Select, Tabs, useToast } from "../components/ui";

type Mode = "single" | "scan";

export function AddDevice() {
  const { t } = useI18n();
  const nav = useNavigate();
  const toast = useToast();
  const { isStaff, tenants, tenant } = useSession();
  const [params, setParams] = useSearchParams();
  const mode: Mode = params.get("tab") === "scan" ? "scan" : "single";
  const setMode = (m: Mode) => {
    const next = new URLSearchParams(params);
    if (m === "scan") next.set("tab", "scan");
    else next.delete("tab");
    setParams(next, { replace: true });
  };
  const pre = prefillFromQuery(params);
  // The URL may name a customer only for staff who can see it.
  const owner = isStaff && tenants.some((x) => x.id === pre.tenant_id) ? pre.tenant_id! : tenant;

  return (
    <div>
      <Breadcrumb items={[{ label: t("dev.title"), to: "/devices" }, { label: t("add.title") }]} />
      <PageHead title={t("add.title")} sub={t("add.sub")} />
      <div className="add-tabs">
        <Tabs<Mode>
          value={mode}
          onChange={setMode}
          items={[
            { id: "single", label: t("add.single"), icon: <IconRouter /> },
            { id: "scan", label: t("add.discovery"), icon: <IconRadar2 /> },
          ]}
        />
      </div>
      {mode === "single" ? (
        <DeviceForm
          initial={{ ...emptyDevice(owner), ...pre, tenant_id: owner }}
          submitLabel={t("add.submit")}
          onCancel={() => nav("/devices")}
          onSubmit={async (v) => {
            const d = await api.post<Device>("/devices", v);
            toast(t("common.saved"));
            nav(`/devices/${d.id}`);
          }}
          aside={(v) => <BeforeAdding value={v} />}
        />
      ) : (
        <Discovery />
      )}
    </div>
  );
}

/** What has to be in place on the network before a device can be read. */
function BeforeAdding({ value }: { value: DeviceFormValue }) {
  const { t } = useI18n();
  const id = useId();
  const ip = value.ip.trim();
  const port = value.snmp_port;
  return (
    <aside className="pnl before" aria-labelledby={id}>
      <h2 id={id}>{t("add.before")}</h2>
      <p>{t("add.beforeSub")}</p>
      <ul>
        <li>
          <IconPlugConnected size={18} />
          <div>
            <h3>{t("add.beforeSnmp")}</h3>
            <p>{t("add.beforeSnmpText")}</p>
          </div>
        </li>
        <li>
          <IconKey size={18} />
          <div>
            <h3>{t("add.beforeCred")}</h3>
            <p>{t("add.beforeCredText")}</p>
          </div>
        </li>
        <li>
          <IconWorld size={18} />
          <div>
            <h3>{t("add.beforeFirewall", { port })}</h3>
            <p>{t("add.beforeFirewallText")}</p>
            <p className="before-rule">
              {t("add.firewallFrom", { port })} {ip ? <span className="mono">{ip}</span> : t("add.firewallNoIp")}
            </p>
          </div>
        </li>
      </ul>
    </aside>
  );
}

function Discovery() {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { isStaff, tenants, tenant: picked, scope } = useSession();
  const reasonId = useId();
  const [tenant, setTenant] = useState(picked);
  const [cidr, setCidr] = useState("");
  const [chosen, setChosen] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const creds = useAsync(() => (tenant ? api.get<Credential[]>(`/credentials${qs({ tenant })}`) : Promise.resolve([])), [tenant]);
  const jobs = useAsync(() => api.get<DiscoveryJob[]>(`/discovery${qs(scope)}`), [scope]);
  const running = (jobs.data ?? []).some((j) => j.status === "pending" || j.status === "running");
  useInterval(() => running && jobs.reload(), 3000);
  const reason = scanBlockReason(tenant, cidr, chosen, t);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (reason) return;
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
      <form className="pnl dform" onSubmit={submit}>
        <FormSection title={t("add.discovery")} help={t("add.scanHelp")}>
          {isStaff && (
            <Field label={t("common.tenant")} required wide>
              {(id) => (
                <Select
                  id={id}
                  value={tenant}
                  placeholder={t("common.pickTenant")}
                  searchable={tenants.length > 8}
                  options={tenants.map((x) => ({ value: x.id, label: x.name, icon: <IconBuilding /> }))}
                  onChange={(x) => {
                    setTenant(x);
                    setChosen([]);
                  }}
                />
              )}
            </Field>
          )}
          <Field label={t("add.cidr")} help={t("add.cidrHelp")} required wide>
            {(id) => <input id={id} className="mono" required value={cidr} onChange={(e) => setCidr(e.target.value)} placeholder="10.10.0.0/24" autoComplete="off" />}
          </Field>
          <fieldset className="field-wide checks">
            <legend>{t("add.creds")}</legend>
            {creds.error ? (
              <ErrorNote error={creds.error} onRetry={creds.reload} />
            ) : (creds.data ?? []).length === 0 ? (
              <p className="muted">
                {t("add.needCredential")} <Link to="/credentials">{t("cr.add")}</Link>
              </p>
            ) : (
              (creds.data ?? []).map((c) => (
                <label key={c.id} className="check">
                  <input type="checkbox" checked={chosen.includes(c.id)} onChange={(e) => setChosen(e.target.checked ? [...chosen, c.id] : chosen.filter((x) => x !== c.id))} />
                  {c.name} (v{c.version})
                </label>
              ))
            )}
            <small>{t("add.credsHelp")}</small>
          </fieldset>
        </FormSection>
        {!!err && (
          <div className="dform-error">
            <ErrorNote error={err} />
          </div>
        )}
        <FormFoot reason={reason} reasonId={reasonId}>
          <button className="btn btn-primary" disabled={busy || !!reason} aria-describedby={reason ? reasonId : undefined}>
            <IconRadar2 />
            {t("add.start")}
          </button>
        </FormFoot>
      </form>
      <Panel title={t("add.jobs")} flush>
        <ErrorNote error={jobs.error} onRetry={jobs.reload} />
        {(jobs.data ?? []).length === 0 ? (
          <p className="act-none">{t("add.noJobs")}</p>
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
                  <td className="mono">{j.cidr}</td>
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
      </Panel>
    </>
  );
}
