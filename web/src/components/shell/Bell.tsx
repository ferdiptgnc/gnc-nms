// The bell: how many alerts nobody has acknowledged, and a panel with the ten
// newest active ones.
import { useEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { api, qs, type Alert } from "../../api";
import { useAsync } from "../../hooks";
import { useLive } from "../../live";
import { useSession } from "../../session";
import { useI18n } from "../../i18n";
import { fmtTime } from "../../format";
import { alertDescription } from "../../pages/dashboardData";
import { ErrorNote, Led, Loading, SevBadge, Tooltip } from "../ui";
import { useFloating } from "../ui/floating";
import { IconBell } from "../icons";

const SEVERITY_LED = { critical: "down", warning: "warning", info: "unknown" } as const;

function Recent() {
  const { t, locale } = useI18n();
  const { scope, isStaff, tenant } = useSession();
  const list = useAsync(() => api.get<Alert[]>(`/alerts${qs({ ...scope, state: "open", limit: 10 })}`), [scope]);
  useLive(["alert"], list.reload);

  if (!list.data) return list.error ? <ErrorNote error={list.error} onRetry={list.reload} /> : <Loading />;
  if (!list.data.length) return <p className="bell-empty">{t("al.empty")}</p>;
  return (
    <ul className="bell-list">
      {list.data.map((a) => {
        const held = a.held_devices.length + a.held_hidden;
        const by = a.acked_by_name || a.acked_by_email;
        return (
          <li key={a.id}>
            <Link to={a.device_id ? `/devices/${a.device_id}` : "/alerts"} className="bell-item">
              <span className="bell-title">
                <Led status={SEVERITY_LED[a.severity]} />
                <span>{a.device_name ?? a.tenant_name}</span>
                <SevBadge sev={a.severity} />
              </span>
              <span>{alertDescription(a, t)}</span>
              <span className="bell-meta">
                {isStaff && !tenant && <span>{a.tenant_name}</span>}
                <span>{fmtTime(a.started_at, locale)}</span>
                {by && <span>{t("al.ackedBy", { who: by })}</span>}
              </span>
              {held > 0 && <span className="bell-meta">{t("bell.held", { n: held })}</span>}
            </Link>
          </li>
        );
      })}
    </ul>
  );
}

export function Bell({ unacked }: { unacked: number }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const loc = useLocation();
  useFloating(open, button, panel, { align: "end", onDismiss: () => setOpen(false) });
  useEffect(() => {
    if (open) panel.current?.focus();
  }, [open]);
  useEffect(() => setOpen(false), [loc.key]);
  const name = unacked ? `${t("bell.title")}, ${t("nav.unacked", { n: unacked })}` : t("bell.title");

  return (
    <div
      className="bell"
      onKeyDown={(e) => {
        if (!open || e.key !== "Escape") return;
        e.preventDefault();
        setOpen(false);
        button.current?.focus();
      }}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false);
      }}
    >
      <Tooltip label={name} off={open}>
        <button ref={button} type="button" className="bell-btn" aria-label={name} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}>
          <IconBell size={18} />
          {unacked > 0 && <span className="badge badge-down bell-count">{unacked > 99 ? "99+" : unacked}</span>}
        </button>
      </Tooltip>
      {open && (
        <div ref={panel} popover="manual" role="dialog" aria-label={t("bell.title")} tabIndex={-1} className="float bell-panel">
          <header>
            <h2>{t("bell.title")}</h2>
            <Link to="/alerts">{t("bell.all")}</Link>
          </header>
          <Recent />
        </div>
      )}
    </div>
  );
}
