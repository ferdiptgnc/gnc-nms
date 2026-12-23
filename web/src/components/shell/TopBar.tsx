// The top bar: global search, live state, customer, bell and account.
import type { Ref } from "react";
import { useI18n, type Key } from "../../i18n";
import { useLiveStatus, type LiveStatus } from "../../live";
import { Led } from "../ui";
import { IconMenu2 } from "../icons";
import { Bell } from "./Bell";
import { CustomerSelect } from "./CustomerSelect";
import { GlobalSearch } from "./GlobalSearch";
import { UserMenu } from "./UserMenu";

const LIVE: Record<LiveStatus, { led: "up" | "warning" | "down"; text: Key }> = {
  live: { led: "up", text: "live.on" },
  reconnecting: { led: "warning", text: "live.reconnecting" },
  down: { led: "down", text: "live.down" },
};

export function TopBar({
  unacked,
  menuRef,
  menuOpen,
  onMenu,
}: {
  unacked: number;
  menuRef: Ref<HTMLButtonElement>;
  menuOpen: boolean;
  onMenu: () => void;
}) {
  const { t } = useI18n();
  const status = useLiveStatus();
  const live = LIVE[status];
  return (
    <header className="topbar">
      <button ref={menuRef} type="button" className="icon-btn menu-btn" aria-label={t("nav.menu")} aria-expanded={menuOpen} onClick={onMenu}>
        <IconMenu2 size={18} />
      </button>
      <GlobalSearch />
      <div className="topbar-right">
        <span className={`live live-${status}`} role="status" title={t(live.text)}>
          <Led status={live.led} />
          <span className="live-text">{t(live.text)}</span>
        </span>
        <CustomerSelect />
        <Bell unacked={unacked} />
        <UserMenu />
      </div>
    </header>
  );
}
