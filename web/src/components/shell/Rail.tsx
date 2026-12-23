// The navy navigation rail. `collapsed` shows icons only, each named by its
// label and a tooltip; the drawer below 768px always shows the full rail.
import { NavLink } from "react-router-dom";
import type { Ref } from "react";
import { useSession } from "../../session";
import { useI18n, type Key } from "../../i18n";
import { productName, productTagline } from "../../theme";
import { Tooltip } from "../ui";
import {
  IconAdjustmentsHorizontal, IconAlertTriangle, IconBuilding, IconFileReport, IconKey, IconLayoutDashboard, IconLayoutSidebarLeftCollapse,
  IconLayoutSidebarLeftExpand, IconListSearch, IconMap2, IconNetwork, IconRouter, IconSend, IconTopologyStar3, IconUsers,
  type IconProps,
} from "../icons";

type Item = { to: string; key: Key; icon: (p: IconProps) => React.ReactNode; show?: boolean; count?: number };

export function Rail({
  ref,
  unacked,
  collapsed,
  onToggle,
}: {
  ref?: Ref<HTMLElement>;
  unacked: number;
  collapsed: boolean;
  /** Absent where the width decides: icons from 768 to 1279px, the full drawer below. */
  onToggle?: () => void;
}) {
  const { t } = useI18n();
  const { me, isStaff } = useSession();
  const role = me?.user.role;

  const groups: { title: Key; items: Item[] }[] = [
    {
      title: "nav.monitor",
      items: [
        { to: "/", key: "nav.dashboard", icon: IconLayoutDashboard },
        { to: "/devices", key: "nav.devices", icon: IconRouter },
        { to: "/map", key: "nav.map", icon: IconMap2 },
        { to: "/alerts", key: "nav.alerts", icon: IconAlertTriangle, count: unacked },
        { to: "/clients", key: "nav.clients", icon: IconListSearch },
        { to: "/reports", key: "nav.reports", icon: IconFileReport },
      ],
    },
    {
      title: "nav.settings",
      items: [
        { to: "/rules", key: "nav.rules", icon: IconAdjustmentsHorizontal },
        { to: "/channels", key: "nav.channels", icon: IconSend },
        { to: "/credentials", key: "nav.credentials", icon: IconKey, show: role !== "tenant_viewer" },
      ],
    },
    {
      title: "nav.admin",
      items: [
        { to: "/tenants", key: "nav.tenants", icon: IconBuilding, show: isStaff },
        { to: "/pollers", key: "nav.pollers", icon: IconTopologyStar3, show: isStaff },
        { to: "/users", key: "nav.users", icon: IconUsers, show: role === "platform_admin" || role === "tenant_admin" },
      ],
    },
  ];
  const Toggle = collapsed ? IconLayoutSidebarLeftExpand : IconLayoutSidebarLeftCollapse;
  const toggleLabel = t(collapsed ? "nav.expand" : "nav.collapse");

  return (
    // The rail is a full-height column; its contents stay in view while the
    // page scrolls.
    <aside ref={ref} className="rail">
      <div className="rail-inner">
        <div className="rail-brand">
          <span className="rail-logo">
            <IconNetwork size={20} />
          </span>
          <span className="rail-name">
            <strong>{productName}</strong>
            <span>{productTagline}</span>
          </span>
        </div>
        <nav aria-label={t("nav.menu")}>
          {groups.map((g) => {
            const items = g.items.filter((i) => i.show !== false);
            if (!items.length) return null;
            return (
              <div className="nav-group" key={g.title}>
                <p className="nav-title">{t(g.title)}</p>
                {items.map((i) => {
                  const name = i.count ? `${t(i.key)}, ${t("nav.unacked", { n: i.count })}` : t(i.key);
                  return (
                    <Tooltip key={i.to} label={name} off={!collapsed}>
                      <NavLink to={i.to} end={i.to === "/"} aria-label={collapsed ? name : undefined} className={({ isActive }) => (isActive ? "nav-link on" : "nav-link")}>
                        <i.icon size={18} />
                        <span className="nav-label">{t(i.key)}</span>
                        {!!i.count && <span className="badge badge-down nav-badge">{i.count > 99 ? "99+" : i.count}</span>}
                      </NavLink>
                    </Tooltip>
                  );
                })}
              </div>
            );
          })}
        </nav>
        {onToggle && (
          <div className="rail-foot">
            <Tooltip label={toggleLabel} off={!collapsed}>
              <button type="button" className="nav-link" aria-label={collapsed ? toggleLabel : undefined} onClick={onToggle}>
                <Toggle size={18} />
                <span className="nav-label">{toggleLabel}</span>
              </button>
            </Tooltip>
          </div>
        )}
      </div>
    </aside>
  );
}
