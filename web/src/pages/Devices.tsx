// The device list: search, status, vendor and location filters over the
// devices of the caller's view, 25 to a page.
import { useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { api, qs, type Device, type Status } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useLive } from "../live";
import { canEditTenant, useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtAgo, fmtDuration, fmtNum } from "../format";
import { DeviceForm, fromDevice } from "../components/DeviceForm";
import { systemName, vendorName } from "../components/deviceNames";
import { IconDotsVertical, IconPencil, IconPlus, IconRadar2, IconRefresh, IconRouter, IconSearch, IconTrash } from "../components/icons";
import { ConfirmDelete, Empty, ErrorNote, Loading, Menu, Modal, PageHead, Segmented, Select, Sparkline, StatusBadge, errText, useToast, type MenuItem } from "../components/ui";

const PAGE = 25;
/** The statuses always offered; flapping and unknown only when a device has them. */
const SHOWN: Status[] = ["down", "unreachable", "warning", "up"];
const STATUSES: Status[] = ["down", "unreachable", "flapping", "warning", "up", "unknown"];
const PROBLEMS: Status[] = ["down", "unreachable", "flapping", "warning"];

type Sparks = Record<string, [number, number][]>;

const distinct = (xs: string[]) => [...new Set(xs.filter(Boolean))].sort((a, b) => a.localeCompare(b));

export function Devices() {
  const { t } = useI18n();
  const toast = useToast();
  const { scope, tenant, me } = useSession();
  const [params, setParams] = useSearchParams();
  const status = (params.get("status") ?? "") as Status | "";
  const [q, setQ] = useState(params.get("q") ?? "");
  const [vendor, setVendor] = useState("");
  const [location, setLocation] = useState("");
  const [page, setPage] = useState(0);
  // Held here with the device as it was opened: a row can leave the page (a
  // status filter, a live update) while its dialog is in use.
  const [dialog, setDialog] = useState<{ kind: "edit" | "delete"; device: Device } | null>(null);
  const list = useAsync(() => api.get<Device[]>(`/devices${qs(scope)}`), [scope]);
  useLive(["device"], list.reload);
  useEffect(() => setPage(0), [q, status, vendor, location, tenant]);

  const all = list.data ?? [];
  const vendors = distinct(all.map((d) => d.vendor));
  const locations = distinct(all.map((d) => d.location));
  // A choice another customer does not have is dropped, not left invisible.
  const vendorOn = vendors.includes(vendor) ? vendor : "";
  const locationOn = locations.includes(location) ? location : "";
  const needle = q.trim().toLowerCase();
  const found = all.filter(
    (d) =>
      (!vendorOn || d.vendor === vendorOn) &&
      (!locationOn || d.location === locationOn) &&
      (!needle || [d.hostname, d.ip, d.sys_name, d.vendor, d.model, d.location].some((s) => s.toLowerCase().includes(needle))),
  );
  const count = (of: Device[], s: Status) => of.filter((d) => d.status === s).length;
  const rows = status ? found.filter((d) => d.status === status) : found;
  const last = Math.max(0, Math.ceil(rows.length / PAGE) - 1);
  const at = Math.min(page, last);
  const shown = rows.slice(at * PAGE, (at + 1) * PAGE);

  // One request for the whole page of rows.
  const ids = shown.map((d) => d.id).join(",");
  const sparks = useAsync(() => (ids ? api.get<Sparks>(`/devices/sparklines?ids=${ids}&kind=rtt`) : Promise.resolve<Sparks>({})), [ids]);
  useInterval(() => {
    list.reload();
    sparks.reload();
  }, 60_000);

  const setStatus = (s: string) => {
    const next = new URLSearchParams(params);
    if (s) next.set("status", s);
    else next.delete("status");
    setParams(next, { replace: true });
  };

  const summary =
    list.data &&
    [
      t("dev.summary", { n: all.length, m: new Set(all.map((d) => `${d.tenant_id}|${d.location}`)).size }),
      PROBLEMS.filter((s) => count(all, s))
        .map((s) => `${count(all, s)} ${t(`status.${s}`).toLowerCase()}`)
        .join(", "),
    ]
      .map((s, i) => (i && s ? `${s}.` : s))
      .join(" ");

  const actions = me?.can_edit && (
    <>
      <Link className="btn" to="/devices/new?tab=scan">
        <IconRadar2 />
        {t("dev.scan")}
      </Link>
      <Link className="btn btn-primary" to="/devices/new">
        <IconPlus />
        {t("dev.add")}
      </Link>
    </>
  );

  return (
    <div>
      <PageHead title={t("dev.title")} sub={summary}>
        {actions}
      </PageHead>
      <ErrorNote error={list.error} onRetry={list.reload} />
      {!list.data ? (
        !list.error && <Loading />
      ) : all.length === 0 ? (
        <Empty
          action={
            me?.can_edit && (
              <Link className="btn btn-primary" to="/devices/new">
                <IconPlus />
                {t("dev.add")}
              </Link>
            )
          }
        >
          {t("dev.none")}
        </Empty>
      ) : (
        <div className="pnl dlist">
          <div className="dbar">
            <label className="dsearch">
              <IconSearch />
              <input type="search" placeholder={t("dev.search")} aria-label={t("dev.search")} value={q} onChange={(e) => setQ(e.target.value)} />
            </label>
            <Segmented<Status | "">
              label={t("dev.statusFilter")}
              value={status}
              onChange={setStatus}
              items={[
                { id: "", label: t("dev.all"), count: found.length },
                ...STATUSES.filter((s) => SHOWN.includes(s) || s === status || count(found, s)).map((s) => ({ id: s, label: t(`status.${s}`), status: s, count: count(found, s) })),
              ]}
            />
            <div className="dbar-selects">
              <Select
                aria-label={t("dev.vendorFilter")}
                value={vendorOn}
                onChange={setVendor}
                options={[{ value: "", label: t("dev.allVendors") }, ...vendors.map((x) => ({ value: x, label: vendorName(x) }))]}
              />
              <Select
                aria-label={t("dev.locationFilter")}
                value={locationOn}
                onChange={setLocation}
                searchable={locations.length > 8}
                options={[{ value: "", label: t("dev.allLocations") }, ...locations.map((x) => ({ value: x, label: x }))]}
              />
            </div>
          </div>
          {rows.length === 0 ? (
            <p className="act-none">{t("dev.empty")}</p>
          ) : (
            <div className="table-scroll">
              <table className="table dtable">
                <thead>
                  <tr>
                    <th>{t("col.status")}</th>
                    <th>{t("col.host")}</th>
                    <th>{t("col.tenantLocation")}</th>
                    <th>{t("col.vendorModel")}</th>
                    <th className="r">{t("col.uptime")}</th>
                    <th>{t("col.latency24")}</th>
                    <th>{t("col.lastPoll")}</th>
                    <th>
                      <span className="sr-only">{t("col.menu")}</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {shown.map((d) => (
                    <Row key={d.id} d={d} points={sparks.data?.[d.id]} onChanged={list.reload} onDialog={(kind) => setDialog({ kind, device: d })} />
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className="dpages">
            <p role="status">
              {rows.length > 0 && t("dev.range", { a: at * PAGE + 1, b: at * PAGE + shown.length, n: rows.length })}
              {sparks.error && <span className="sub">{t("dev.sparkError")}</span>}
            </p>
            {last > 0 && (
              <nav aria-label={t("dev.pages")}>
                <button type="button" className="btn btn-small" disabled={at === 0} onClick={() => setPage(at - 1)}>
                  {t("dev.prev")}
                </button>
                <button type="button" className="btn btn-small" disabled={at === last} onClick={() => setPage(at + 1)}>
                  {t("dev.next")}
                </button>
              </nav>
            )}
          </div>
        </div>
      )}
      {dialog?.kind === "edit" && (
        <Modal title={t("det.edit")} onClose={() => setDialog(null)} wide>
          <DeviceForm
            initial={fromDevice(dialog.device)}
            editing={dialog.device.id}
            parentHidden={dialog.device.parent_outside_scope}
            // The pin comes from the live list, so that a reset shows.
            pin={all.find((d) => d.id === dialog.device.id)?.api_cert_sha256}
            onPinReset={list.reload}
            submitLabel={t("common.save")}
            onCancel={() => setDialog(null)}
            onSubmit={async (v) => {
              await api.patch<Device>(`/devices/${dialog.device.id}`, v);
              setDialog(null);
              toast(t("common.saved"));
              list.reload();
            }}
          />
        </Modal>
      )}
      {dialog?.kind === "delete" && (
        <ConfirmDelete
          name={dialog.device.hostname}
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            await api.del(`/devices/${dialog.device.id}`);
            toast(t("common.deleted"));
            list.reload();
          }}
        />
      )}
    </div>
  );
}

function Row({ d, points, onChanged, onDialog }: { d: Device; points?: [number, number][]; onChanged: () => void; onDialog: (kind: "edit" | "delete") => void }) {
  const { t } = useI18n();
  const { me } = useSession();
  const toast = useToast();
  const navigate = useNavigate();
  const reachable = d.status !== "down" && d.status !== "unreachable";
  const rtt = reachable && d.icmp_rtt_ms > 0 ? `${fmtNum(d.icmp_rtt_ms)} ms` : "—";
  const system = systemName(d.os, d.version);

  const poll = async () => {
    toast(t("det.polling"));
    try {
      await api.post<Device>(`/devices/${d.id}/poll`);
      toast(t("det.polled"));
      onChanged();
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };
  const items: MenuItem[] = [{ label: t("dev.open"), icon: <IconRouter />, onSelect: () => navigate(`/devices/${d.id}`) }];
  if (me?.can_ack) items.push({ label: t("det.pollNow"), icon: <IconRefresh />, onSelect: poll });
  if (canEditTenant(me, d.tenant_id)) {
    items.push(
      { label: t("det.edit"), icon: <IconPencil />, onSelect: () => onDialog("edit") },
      { label: t("det.delete"), icon: <IconTrash />, onSelect: () => onDialog("delete"), danger: true },
    );
  }

  return (
    <tr className={d.status === "down" || d.status === "warning" ? `row-${d.status}` : undefined}>
      <td>
        <StatusBadge status={d.status} reason={d.status_reason} />
      </td>
      <td>
        <Link to={`/devices/${d.id}`} className="strong">
          {d.hostname}
        </Link>
        <span className="sub mono">{d.ip}</span>
        {d.disabled && <span className="sub">{t("dash.disabled")}</span>}
      </td>
      <td>
        {d.tenant_name}
        {d.location && <span className="sub">{d.location}</span>}
      </td>
      <td>
        {[vendorName(d.vendor), d.model].filter(Boolean).join(" ") || "—"}
        {system && <span className="sub">{system}</span>}
      </td>
      <td className="r num">{reachable && d.uptime_s ? fmtDuration(d.uptime_s, t) : "—"}</td>
      <td className="num">
        <span className="dlat">
          {points && points.length > 1 && <Sparkline points={points} w={64} h={20} />}
          {rtt}
        </span>
      </td>
      <td>{fmtAgo(d.last_polled_at, t)}</td>
      <td className="r">
        <Menu className="btn btn-quiet row-menu" label={t("dev.actions", { name: d.hostname })} trigger={<IconDotsVertical />} items={items} />
      </td>
    </tr>
  );
}
