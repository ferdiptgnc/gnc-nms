// Global search: devices, clients and, for GNC staff, customers. Ctrl K or "/"
// focuses it, arrows pick a result, Enter opens it, Esc closes it.
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, qs, type SearchResult } from "../../api";
import { useI18n, type Key } from "../../i18n";
import { errText, Led } from "../ui";
import { IconBuilding, IconDeviceDesktop, IconSearch } from "../icons";
import { flattenResults, moveSelection, type FlatResult, type SearchGroup } from "./searchNav";

const MIN = 2;
const HEADINGS: Record<SearchGroup, Key> = { devices: "nav.devices", clients: "search.clients", tenants: "nav.tenants" };

type Answer = { q: string; data?: SearchResult; error?: unknown };

/** True where "/" is a character or a type-ahead key rather than the shortcut. */
function takesText(el: EventTarget | null): boolean {
  return el instanceof HTMLElement && (el.isContentEditable || !!el.closest('input, textarea, select, [role="listbox"], [role="menu"]'));
}

export function GlobalSearch() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [answer, setAnswer] = useState<Answer | null>(null);
  const input = useRef<HTMLInputElement>(null);
  /** Where Esc sends the focus back to after a shortcut brought it here. */
  const cameFrom = useRef<HTMLElement | null>(null);
  const q = query.trim();

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      const ctrlK = (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k";
      const slash = e.key === "/" && !e.ctrlKey && !e.metaKey && !e.altKey && !takesText(e.target);
      // A modal dialog keeps the focus, so the shortcuts wait for it to close.
      if (!(ctrlK || slash) || e.defaultPrevented || document.querySelector("dialog[open]")) return;
      e.preventDefault();
      if (document.activeElement !== input.current) cameFrom.current = document.activeElement as HTMLElement | null;
      input.current?.focus();
      input.current?.select();
      setOpen(true);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    if (q.length < MIN) {
      setAnswer(null);
      return;
    }
    let stale = false;
    const id = window.setTimeout(() => {
      api
        .get<SearchResult>(`/search${qs({ q })}`)
        .then((data) => !stale && (setAnswer({ q, data }), setActive(0)))
        .catch((error: unknown) => !stale && setAnswer({ q, error }));
    }, 200);
    return () => {
      stale = true;
      window.clearTimeout(id);
    };
  }, [q]);

  const data = q.length >= MIN ? answer?.data : undefined;
  const flat = data ? flattenResults(data) : [];
  const fresh = answer?.q === q;
  const shown = open && q.length > 0;
  const optId = (i: number) => `search-opt-${i}`;

  useEffect(() => {
    if (shown) document.getElementById(optId(active))?.scrollIntoView({ block: "nearest" });
  }, [shown, active]);

  const done = () => {
    setOpen(false);
    setQuery("");
    cameFrom.current = null;
    input.current?.blur();
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") {
      e.preventDefault(); // a search box would also clear itself
      if (shown) {
        setOpen(false);
        return;
      }
      const back = cameFrom.current;
      cameFrom.current = null;
      if (back?.isConnected && back !== document.body) back.focus();
      else input.current?.blur();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!shown) setOpen(true);
      else setActive(moveSelection(active, e.key === "ArrowDown" ? 1 : -1, flat.length));
    } else if (e.key === "Enter") {
      e.preventDefault();
      // Results of an earlier text are not what Enter should open.
      const hit = shown && fresh ? flat[active] : undefined;
      if (!hit) return;
      navigate(hit.href);
      done();
    }
  };

  const row = (hit: FlatResult): { lead: ReactNode; title: ReactNode; meta: ReactNode } => {
    if (hit.group === "devices") {
      const d = data!.devices[hit.index];
      return {
        lead: <Led status={d.status} />,
        title: d.hostname || d.ip,
        meta: (
          <>
            <span>{t(`status.${d.status}` as Key)}</span>
            <span className="mono">{d.ip}</span>
            <span>{d.tenant_name}</span>
          </>
        ),
      };
    }
    if (hit.group === "clients") {
      const c = data!.clients[hit.index];
      return {
        lead: <IconDeviceDesktop />,
        title: c.name || <span className="mono">{c.mac}</span>,
        meta: (
          <>
            {c.name && <span className="mono">{c.mac}</span>}
            {c.ip && <span className="mono">{c.ip}</span>}
            <span>{c.device_name}</span>
          </>
        ),
      };
    }
    return { lead: <IconBuilding />, title: data!.tenants[hit.index].name, meta: null };
  };

  let note = "";
  if (q.length < MIN) note = t("search.hint", { n: MIN });
  else if (answer?.error && fresh) note = errText(answer.error, t);
  else if (!fresh) note = t("search.loading");
  else if (!flat.length) note = t("search.none", { q });

  return (
    <div
      className="gsearch"
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false);
      }}
    >
      <IconSearch />
      <input
        ref={input}
        type="search"
        role="combobox"
        autoComplete="off"
        spellCheck={false}
        maxLength={100}
        aria-label={t("search.placeholder")}
        aria-keyshortcuts="Control+K /"
        aria-autocomplete="list"
        aria-expanded={shown}
        aria-controls="search-results"
        aria-activedescendant={shown && flat[active] ? optId(active) : undefined}
        placeholder={t("search.placeholder")}
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setActive(0);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onClick={() => setOpen(true)}
        onKeyDown={onKeyDown}
      />
      <kbd aria-hidden="true">Ctrl K</kbd>
      <div className="gsearch-pop" hidden={!shown}>
        <div id="search-results" role="listbox" aria-label={t("search.results")}>
          {(["devices", "clients", "tenants"] as const).map((group) => {
            const hits = flat.map((hit, i) => ({ hit, i })).filter((x) => x.hit.group === group);
            if (!hits.length) return null;
            return (
              <div key={group} role="group" aria-label={t(HEADINGS[group])}>
                <div className="listbox-group" aria-hidden="true">
                  {t(HEADINGS[group])}
                </div>
                {hits.map(({ hit, i }) => {
                  const r = row(hit);
                  return (
                    <Link
                      key={hit.href + i}
                      id={optId(i)}
                      to={hit.href}
                      role="option"
                      tabIndex={-1}
                      aria-selected={i === active}
                      className={i === active ? "option active" : "option"}
                      onPointerMove={() => setActive(i)}
                      // Keeps the focus in the input, so the list stays open.
                      onPointerDown={(e) => e.preventDefault()}
                      onClick={done}
                    >
                      <span className="gsearch-lead">{r.lead}</span>
                      <span className="option-label">{r.title}</span>
                      <span className="gsearch-meta">{r.meta}</span>
                    </Link>
                  );
                })}
              </div>
            );
          })}
        </div>
        <p className={note ? "listbox-empty" : "sr-only"} role="status">
          {note}
        </p>
      </div>
    </div>
  );
}
