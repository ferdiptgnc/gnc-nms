// Session: the signed-in user, the tenants they may see, and the tenant
// picker selection used by staff (platform admin and NOC).
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, setUnauthorizedHandler, type Me, type Tenant } from "./api";
import { useI18n } from "./i18n";
import { startLive, stopLive } from "./live";

type Session = {
  me: Me | null;
  loading: boolean;
  /** Selected tenant for staff; 0 means all tenants. Tenant users always get their own. */
  tenant: number;
  setTenant: (id: number) => void;
  isStaff: boolean;
  tenants: Tenant[];
  tenantName: (id: number) => string;
  /** Query parameter fragment for list endpoints: { tenant: id } or {}. */
  scope: { tenant?: number };
  refresh: () => Promise<void>;
  login: (email: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
  expired: boolean;
};

const SessionContext = createContext<Session | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const { setLocale } = useI18n();
  const [me, setMe] = useState<Me | null>(null);
  const [loading, setLoading] = useState(true);
  const [expired, setExpired] = useState(false);
  const [picked, setPicked] = useState<number>(() => Number(localStorage.getItem("gnc.tenant") || 0));

  const apply = useCallback(
    (m: Me | null) => {
      setMe(m);
      if (m) {
        setLocale(m.user.locale === "en" ? "en" : "id");
        startLive();
      } else stopLive();
    },
    [setLocale],
  );

  const refresh = useCallback(async () => {
    try {
      apply(await api.get<Me>("/me"));
    } catch {
      apply(null);
    } finally {
      setLoading(false);
    }
  }, [apply]);

  const signedIn = useRef(false);
  signedIn.current = me !== null;

  useEffect(() => {
    // A 401 means "session expired" only if someone was signed in; the
    // probe on page load answers 401 for every visitor.
    setUnauthorizedHandler(() => {
      if (signedIn.current) setExpired(true);
      apply(null);
    });
    void refresh();
  }, [refresh, apply]);

  const login = useCallback(
    async (email: string, password: string) => {
      await api.post("/auth/login", { email, password });
      setExpired(false);
      apply(await api.get<Me>("/me"));
    },
    [apply],
  );

  const logout = useCallback(async () => {
    try {
      await api.post("/auth/logout");
    } finally {
      apply(null);
    }
  }, [apply]);

  const value = useMemo<Session>(() => {
    const role = me?.user.role;
    const isStaff = role === "platform_admin" || role === "noc";
    const tenants = me?.tenants ?? [];
    let tenant = 0;
    if (me) {
      if (!isStaff) tenant = me.user.tenant_id ?? tenants[0]?.id ?? 0;
      else if (tenants.some((t) => t.id === picked)) tenant = picked;
    }
    const names = new Map(tenants.map((t) => [t.id, t.name]));
    return {
      me, loading, isStaff, tenants, tenant, expired,
      setTenant: (id: number) => {
        localStorage.setItem("gnc.tenant", String(id));
        setPicked(id);
      },
      tenantName: (id: number) => names.get(id) ?? `#${id}`,
      scope: isStaff && tenant ? { tenant } : {},
      refresh, login, logout,
    };
  }, [me, loading, picked, expired, refresh, login, logout]);

  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): Session {
  const s = useContext(SessionContext);
  if (!s) throw new Error("useSession outside SessionProvider");
  return s;
}

/** canEdit reports whether the user may change configuration of tenant id. */
export function canEditTenant(me: Me | null, id: number): boolean {
  if (!me) return false;
  if (me.user.role === "platform_admin") return true;
  return me.user.role === "tenant_admin" && me.user.tenant_id === id;
}
