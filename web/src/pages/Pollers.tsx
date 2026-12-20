import { useRef, useState, type ChangeEvent, type ReactNode } from "react";
import { useSearchParams } from "react-router-dom";
import { api, type Mib, type Poller } from "../api";
import { useAsync } from "../hooks";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { fmtTime } from "../format";
import { ConfirmDelete, Empty, ErrorNote, Loading, PageHead, Tabs, errText, useToast } from "../components/ui";
import { PollerForm } from "../components/PollerForm";
import { emptyDraft, fromPoller, prefillDraft, scopeSummary, type PollerDraft } from "../components/pollerData";

type Editing = { poller?: Poller; draft: PollerDraft };

export function Pollers() {
  const { t } = useI18n();
  const [tab, setTab] = useState<"pollers" | "mibs">("pollers");
  const [params, setParams] = useSearchParams();
  // /pollers?new=1&oid=...&name=... comes from "Buat poller dari baris ini" in an SNMP walk.
  const [editing, setEditing] = useState<Editing | null>(() =>
    params.get("new") === "1" ? { draft: params.get("oid") ? prefillDraft(params.get("oid")!, params.get("name") ?? "") : emptyDraft("table") } : null,
  );
  const list = useAsync(() => api.get<Poller[]>("/pollers"), []);
  const toast = useToast();

  const copy = async (p: Poller) => {
    try {
      const out = await api.post<Poller>(`/pollers/${p.id}/copy`, {});
      list.reload();
      toast(t("po.copied"));
      setEditing({ poller: out, draft: fromPoller(out) });
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };

  if (editing) {
    return (
      <div>
        <PageHead title={t("po.title")} />
        <PollerForm
          key={editing.poller?.id ?? "new"}
          poller={editing.poller}
          initial={editing.draft}
          onClose={() => {
            setEditing(null);
            if (params.has("new")) setParams({}, { replace: true });
          }}
          onCopy={(p) => void copy(p)}
          onSaved={() => {
            setEditing(null);
            if (params.has("new")) setParams({}, { replace: true });
            list.reload();
            toast(t("common.saved"));
          }}
        />
      </div>
    );
  }

  const add = (
    <button type="button" className="btn btn-primary" onClick={() => setEditing({ draft: emptyDraft("table") })}>
      {t("po.add")}
    </button>
  );

  return (
    <div>
      <PageHead title={t("po.title")} sub={t("po.sub")}>
        {tab === "pollers" && list.data?.length ? add : null}
      </PageHead>
      <Tabs
        value={tab}
        onChange={setTab}
        items={[
          { id: "pollers", label: t("po.tabPollers"), count: list.data?.length },
          { id: "mibs", label: t("po.tabMibs") },
        ]}
      />
      {tab === "pollers" ? (
        <PollerList list={list} add={add} onOpen={(p) => setEditing({ poller: p, draft: fromPoller(p) })} onCopy={(p) => void copy(p)} />
      ) : (
        <MibList />
      )}
    </div>
  );
}

function PollerList({ list, add, onOpen, onCopy }: {
  list: ReturnType<typeof useAsync<Poller[]>>; add: ReactNode; onOpen: (p: Poller) => void; onCopy: (p: Poller) => void;
}) {
  const { t } = useI18n();
  const toast = useToast();
  const [del, setDel] = useState<Poller | null>(null);

  const toggle = async (p: Poller) => {
    try {
      const out = await api.patch<Poller>(`/pollers/${p.id}`, { enabled: !p.enabled });
      list.setData((list.data ?? []).map((x) => (x.id === p.id ? { ...out, assigned: p.assigned, errors: p.errors } : x)));
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };

  if (list.error) return <ErrorNote error={list.error} onRetry={list.reload} />;
  if (!list.data) return <Loading />;
  if (list.data.length === 0) return <Empty action={add}>{t("po.empty")}</Empty>;
  return (
    <>
      <div className="table-wrap">
        <table className="table">
          <thead>
            <tr>
              <th>{t("common.name")}</th>
              <th>{t("po.source")}</th>
              <th>{t("po.assigned")}</th>
              <th>{t("po.status")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data.map((p) => (
              <tr key={p.id} className={p.enabled ? undefined : "row-off"}>
                <td>
                  <button type="button" className="linkish" onClick={() => onOpen(p)}>
                    {p.name}
                  </button>
                  <div className="mono muted small">{p.key}</div>
                </td>
                <td>{source(p, t)}</td>
                <td>
                  {scopeSummary(p.scope, t)}
                  {p.assigned !== undefined && <div className="muted small">{t("po.assignedN", { n: p.assigned })}</div>}
                </td>
                <td>
                  <div className="po-status">
                    <label className="switch">
                      <input type="checkbox" checked={p.enabled} onChange={() => void toggle(p)} aria-label={`${t("common.enabled")} ${p.name}`} />
                      <span aria-hidden="true" />
                    </label>
                    <span>{p.enabled ? t("common.enabled") : t("common.disabled")}</span>
                    {p.builtin && <span className="tag">{t("po.builtin")}</span>}
                    {!!p.errors && <span className="tag tag-down">{t("po.errorsN", { n: p.errors })}</span>}
                  </div>
                </td>
                <td className="r nowrap">
                  <button type="button" className="btn btn-small btn-quiet" onClick={() => onOpen(p)}>
                    {p.builtin ? t("po.viewBuiltin") : t("common.edit")}
                  </button>
                  <button type="button" className="btn btn-small btn-quiet" onClick={() => onCopy(p)}>
                    {t("po.copy")}
                  </button>
                  {!p.builtin && (
                    <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(p)}>
                      {t("common.delete")}
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {del && (
        <ConfirmDelete
          name={del.name}
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/pollers/${del.id}`);
            list.reload();
          }}
        />
      )}
    </>
  );
}

function source(p: Poller, t: ReturnType<typeof useI18n>["t"]): ReactNode {
  const fields = p.definition.fields ?? [];
  if (p.kind === "table") return t("po.tableCols", { n: fields.length });
  const oids = fields.filter((f) => f.oid).map((f) => f.oid!);
  return <span className="mono">{oids[0] ?? ""}{oids.length > 1 ? ` +${oids.length - 1}` : ""}</span>;
}

function MibList() {
  const { t, locale } = useI18n();
  const { me } = useSession();
  const toast = useToast();
  const admin = me?.user.role === "platform_admin";
  const list = useAsync(() => api.get<Mib[]>("/mibs"), []);
  const [del, setDel] = useState<Mib | null>(null);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const upload = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    setBusy(true);
    try {
      const out = await api.post<Mib>("/mibs", { filename: file.name, source: await file.text() });
      list.reload();
      toast(t("po.mibDone", { name: out.module }));
    } catch (x) {
      toast(errText(x, t), "err");
    } finally {
      setBusy(false);
    }
  };

  const action = admin && (
    <>
      <input ref={input} type="file" accept=".mib,.my,.txt,text/plain" hidden onChange={(e) => void upload(e)} />
      <button type="button" className="btn" disabled={busy} onClick={() => input.current?.click()} title={t("po.mibHelp")}>
        {t("po.mibUpload")}
      </button>
    </>
  );

  if (list.error) return <ErrorNote error={list.error} onRetry={list.reload} />;
  if (!list.data) return <Loading />;
  return (
    <>
      {list.data.length === 0 ? (
        <Empty action={action}>{t("po.mibEmpty")}</Empty>
      ) : (
        <>
          {admin && (
            <div className="po-mib-head">
              <span className="muted small">{t("po.mibHelp")}</span>
              {action}
            </div>
          )}
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>{t("po.mibModule")}</th>
                  <th>{t("po.mibFile")}</th>
                  <th className="r">{t("po.mibSize")}</th>
                  <th>{t("po.mibUploadedAt")}</th>
                  {admin && <th />}
                </tr>
              </thead>
              <tbody>
                {list.data.map((m) => (
                  <tr key={m.id}>
                    <td className="mono">{m.module}</td>
                    <td>{m.filename}</td>
                    <td className="r num">{(m.size / 1024).toFixed(1)} KB</td>
                    <td>{fmtTime(m.uploaded_at, locale)}</td>
                    {admin && (
                      <td className="r">
                        <button type="button" className="btn btn-small btn-quiet danger" onClick={() => setDel(m)}>
                          {t("common.delete")}
                        </button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {del && (
        <ConfirmDelete
          name={del.module}
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/mibs/${del.id}`);
            list.reload();
          }}
        />
      )}
    </>
  );
}
