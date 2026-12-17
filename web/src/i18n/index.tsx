import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import { id, type Key } from "./id";
import { en } from "./en";

export type Locale = "id" | "en";
const dicts: Record<Locale, Record<Key, string>> = { id, en };

type Vars = Record<string, string | number>;
type Ctx = { locale: Locale; setLocale: (l: Locale) => void; t: (k: Key, vars?: Vars) => string };

const I18nContext = createContext<Ctx | null>(null);

function initial(): Locale {
  const saved = localStorage.getItem("gnc.locale");
  return saved === "en" ? "en" : "id";
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(initial);
  const setLocale = useCallback((l: Locale) => {
    localStorage.setItem("gnc.locale", l);
    document.documentElement.lang = l;
    setLocaleState(l);
  }, []);
  const t = useCallback(
    (k: Key, vars?: Vars) => {
      const s = dicts[locale][k] ?? k;
      return vars ? s.replace(/\{(\w+)\}/g, (m, name: string) => (name in vars ? String(vars[name]) : m)) : s;
    },
    [locale],
  );
  const value = useMemo(() => ({ locale, setLocale, t }), [locale, setLocale, t]);
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): Ctx {
  const c = useContext(I18nContext);
  if (!c) throw new Error("useI18n outside I18nProvider");
  return c;
}

export type { Key };
