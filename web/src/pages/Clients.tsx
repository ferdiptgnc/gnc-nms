// Cari klien: find a customer device across every router in view. Searches by
// GNC staff are audited, so a request is sent only when the form is submitted
// (or the user asks to retry it), never while typing.
import { useEffect, useRef, useState, type FormEvent } from "react";
import { useLocation, useSearchParams } from "react-router-dom";
import { api, type ClientSearch, type ClientSource } from "../api";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { ClientTable } from "../components/ClientsTab";
import { SOURCES, searchPath } from "../components/clientData";
import { IconSearch } from "../components/icons";
import { Empty, ErrorNote, Loading, PageHead, Select } from "../components/ui";

/** The submitted search and its outcome; neither data nor error means it is still running. */
type Search = { path: string; tenant: number | undefined; data?: ClientSearch; error?: unknown };

export function Clients() {
  const { t } = useI18n();
  const { scope, isStaff, setTenant } = useSession();
  const [q, setQ] = useState("");
  const [source, setSource] = useState<ClientSource | "">("");
  const [showGone, setShowGone] = useState(false);
  const [search, setSearch] = useState<Search | null>(null);
  const seq = useRef(0);

  const run = async (path: string, tenant: number | undefined) => {
    const my = ++seq.current;
    setSearch({ path, tenant });
    let out: Search;
    try {
      out = { path, tenant, data: await api.get<ClientSearch>(path) };
    } catch (error) {
      out = { path, tenant, error };
    }
    if (my === seq.current) setSearch(out);
  };

  // A client opened from the global search arrives as ?q=<mac> and is searched
  // at once: that search covered every customer and offline clients too, so
  // this one does the same.
  const [params] = useSearchParams();
  const { key } = useLocation();
  useEffect(() => {
    const found = params.get("q");
    if (!found) return;
    setQ(found);
    setSource("");
    setShowGone(true);
    if (isStaff) setTenant(0);
    void run(searchPath({ q: found, source: "", showGone: true, tenant: undefined }), undefined);
  }, [key]);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(searchPath({ q, source, showGone, tenant: scope.tenant }), scope.tenant);
  };

  const clear = () => {
    seq.current++;
    setSearch(null);
    setQ("");
  };

  // Results of another customer filter are dropped, not searched again.
  if (search && search.tenant !== scope.tenant) {
    seq.current++;
    setSearch(null);
  }

  return (
    <div>
      <PageHead
        title={t("nav.clients")}
        sub={
          <>
            {t("cs.sub")}
            {isStaff && <> {t("cs.audit")}</>}
          </>
        }
      />
      <section className="pnl">
        <form className="dbar" role="search" onSubmit={submit}>
          <div className="dsearch">
            <IconSearch />
            <input type="search" placeholder={t("cl.search")} aria-label={t("cl.search")} value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
          <div className="dbar-selects cs-source">
            <Select<ClientSource | "">
              aria-label={t("cl.col.source")}
              value={source}
              options={[{ value: "", label: t("cs.allSources") }, ...SOURCES.map((s) => ({ value: s, label: t(`cl.src.${s}`) }))]}
              onChange={setSource}
            />
          </div>
          <label className="check">
            <input type="checkbox" checked={showGone} onChange={(e) => setShowGone(e.target.checked)} />
            {t("cl.showGone")}
          </label>
          <button type="submit" className="btn btn-primary">
            {t("cs.go")}
          </button>
        </form>
        {!search ? (
          <p className="act-none">{t("cs.start")}</p>
        ) : search.error ? (
          <div className="dform-error">
            <ErrorNote error={search.error} onRetry={() => void run(search.path, search.tenant)} />
          </div>
        ) : !search.data ? (
          <Loading />
        ) : search.data.clients.length === 0 ? (
          <Empty action={<button type="button" className="btn" onClick={clear}>{t("cs.clear")}</button>}>{t("cs.none")}</Empty>
        ) : (
          <>
            {search.data.truncated && <p className="act-none">{t("cs.truncated")}</p>}
            <ClientTable clients={search.data.clients} showDevice showTenant={isStaff && !search.tenant} />
          </>
        )}
      </section>
    </div>
  );
}
