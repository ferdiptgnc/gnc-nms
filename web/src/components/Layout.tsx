import { useEffect, useState, type ReactNode } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import { useSession } from "../session";
import { useI18n, type Key } from "../i18n";
import { useLiveState } from "../live";
import { productName } from "../theme";
import { Led } from "./ui";

type Item = { to: string; key: Key; show?: boolean; badge?: ReactNode };

export function Layout({ openAlerts }: { openAlerts: number }) {
  const { t } = useI18n();
  const { me, isStaff, tenants, tenant, setTenant, logout } = useSession();
  const live = useLiveState();
  const [open, setOpen] = useState(false);
  const loc = useLocation();
  useEffect(() => setOpen(false), [loc.pathname]);
  if (!me) return null;
  const role = me.user.role;

  const groups: { title: Key; items: Item[] }[] = [
    {
      title: "nav.monitor",
      items: [
        { to: "/", key: "nav.dashboard" },
        { to: "/devices", key: "nav.devices" },
        { to: "/alerts", key: "nav.alerts", badge: openAlerts > 0 ? (
            <span className="nav-count">
              <Led status="down" />
              {openAlerts}
            </span>
          ) : null },
        { to: "/clients", key: "nav.clients" },
      ],
    },
    {
      title: "nav.settings",
      items: [
        { to: "/rules", key: "nav.rules" },
        { to: "/channels", key: "nav.channels" },
        { to: "/credentials", key: "nav.credentials", show: role !== "tenant_viewer" },
      ],
    },
    {
      title: "nav.admin",
      items: [
        { to: "/tenants", key: "nav.tenants", show: isStaff },
        { to: "/pollers", key: "nav.pollers", show: isStaff },
        { to: "/users", key: "nav.users", show: role === "platform_admin" || role === "tenant_admin" },
      ],
    },
  ];

  return (
    <div className={open ? "shell nav-open" : "shell"}>
      {/* The rail is a full-height column; its contents stay in view while
          the page scrolls. */}
      <aside className="rail">
        <div className="rail-inner">
          <div className="brand">
            <span className="brand-mark">{productName}</span>
          </div>
          <nav aria-label={t("nav.menu")}>
            {groups.map((g) => {
              const items = g.items.filter((i) => i.show !== false);
              if (!items.length) return null;
              return (
                <div className="nav-group" key={g.title}>
                  <p className="nav-title">{t(g.title)}</p>
                  {items.map((i) => (
                    <NavLink key={i.to} to={i.to} end={i.to === "/"} className={({ isActive }) => (isActive ? "nav-link on" : "nav-link")}>
                      <span>{t(i.key)}</span>
                      {i.badge}
                    </NavLink>
                  ))}
                </div>
              );
            })}
          </nav>
          <div className="rail-foot">
            <NavLink to="/profile" className="me-link">
              <span className="me-name">{me.user.name || me.user.email}</span>
              <span className="me-role">{t(`role.${role}` as Key)}</span>
            </NavLink>
            <button type="button" className="btn btn-rail" onClick={() => void logout()}>
              {t("nav.logout")}
            </button>
          </div>
        </div>
      </aside>
      <div className="main">
        <div className="topbar">
          <button type="button" className="icon-btn menu-btn" aria-label={t("nav.menu")} aria-expanded={open} onClick={() => setOpen(!open)}>
            <svg width="18" height="14" viewBox="0 0 18 14" aria-hidden="true">
              <path d="M0 1h18M0 7h18M0 13h18" stroke="currentColor" strokeWidth="2" />
            </svg>
          </button>
          <span className="topbar-brand">{productName}</span>
          <div className="topbar-right">
            {isStaff && tenants.length > 0 && (
              <label className="tenant-pick">
                <span>{t("tenant.label")}</span>
                <select value={tenant} onChange={(e) => setTenant(Number(e.target.value))}>
                  <option value={0}>{t("tenant.all")}</option>
                  {tenants.map((x) => (
                    <option key={x.id} value={x.id}>
                      {x.name}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {!isStaff && tenants[0] && <span className="tenant-fixed">{tenants[0].name}</span>}
            <span className="live" title={live ? t("live.on") : t("live.off")}>
              <Led status={live ? "up" : "unreachable"} label={live ? t("live.on") : t("live.off")} />
              <span className="live-text" aria-hidden="true">
                {live ? t("live.on") : t("live.off")}
              </span>
            </span>
          </div>
        </div>
        <main className="content" id="content">
          <Outlet />
        </main>
      </div>
      {open && <button type="button" className="scrim" aria-label={t("common.close")} onClick={() => setOpen(false)} />}
    </div>
  );
}
