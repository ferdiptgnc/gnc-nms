// The application frame every page sits in: the rail, the top bar and the page.
// From 768 to 1279px the rail is icons only; below that it is a drawer.
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Outlet, useLocation, useSearchParams } from "react-router-dom";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { Rail } from "./shell/Rail";
import { TopBar } from "./shell/TopBar";

function useMedia(query: string): boolean {
  const subscribe = useCallback(
    (changed: () => void) => {
      const m = window.matchMedia(query);
      m.addEventListener("change", changed);
      return () => m.removeEventListener("change", changed);
    },
    [query],
  );
  return useSyncExternalStore(subscribe, () => window.matchMedia(query).matches);
}

export function Layout({ openAlerts }: { openAlerts: number }) {
  const { t } = useI18n();
  const { me, isStaff, setTenant } = useSession();
  const phone = useMedia("(max-width: 767px)");
  const wide = useMedia("(min-width: 1280px)");
  const [pref, setPref] = useState(() => localStorage.getItem("gnc.rail"));
  const [drawer, setDrawer] = useState(false);
  const loc = useLocation();
  const [params, setParams] = useSearchParams();
  const rail = useRef<HTMLElement>(null);
  const menu = useRef<HTMLButtonElement>(null);
  const open = phone && drawer;
  const collapsed = !phone && (!wide || pref === "collapsed");

  useEffect(() => setDrawer(false), [loc.key]);
  useEffect(() => {
    if (!open) return;
    rail.current?.querySelector<HTMLElement>("a")?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setDrawer(false);
      // After the render that makes the page reachable again.
      requestAnimationFrame(() => menu.current?.focus());
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  // A customer found by the global search links to /devices?tenant=N.
  useEffect(() => {
    const id = Number(params.get("tenant"));
    if (loc.pathname !== "/devices" || !id) return;
    if (isStaff) setTenant(id);
    const next = new URLSearchParams(params);
    next.delete("tenant");
    setParams(next, { replace: true });
  }, [loc.key]);

  if (!me) return null;

  const toggle = () => {
    const next = collapsed ? "open" : "collapsed";
    localStorage.setItem("gnc.rail", next);
    setPref(next);
  };

  return (
    <div className={`shell${collapsed ? " rail-collapsed" : ""}${open ? " nav-open" : ""}`}>
      <Rail ref={rail} unacked={openAlerts} collapsed={collapsed} onToggle={wide ? toggle : undefined} />
      <div className="main" inert={open}>
        <TopBar unacked={openAlerts} menuRef={menu} menuOpen={open} onMenu={() => setDrawer(true)} />
        <main className="content" id="content">
          <Outlet />
        </main>
      </div>
      {open && <button type="button" className="scrim" aria-label={t("common.close")} onClick={() => setDrawer(false)} />}
    </div>
  );
}
