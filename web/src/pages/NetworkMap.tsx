// /map: the whole network map with search, modes, the side panel and, for
// those who may, arranging the layout.
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { api, qs, type Topology } from "../api";
import { useAsync, useInterval } from "../hooks";
import { useI18n } from "../i18n";
import { useLive } from "../live";
import { useSession } from "../session";
import { IconArrowsMove } from "../components/icons";
import { MapSidePanel } from "../components/map/MapSidePanel";
import { buildModel, layout, savedPositions, type MapMode, type Positions } from "../components/map/mapModel";
import { NetworkMap, type MapFocus, type MapSelection } from "../components/map/NetworkMap";
import { Empty, ErrorNote, errText, Loading, PageHead, Segmented, Select, useToast } from "../components/ui";

export function NetworkMapPage() {
  const { tenant } = useSession();
  // Another customer is another map: nothing of the last one carries over.
  return <MapView key={tenant} tenant={tenant} />;
}

/** auto: nothing was moved since "arrange automatically", so save no positions. */
type Draft = { positions: Positions; auto: boolean };

function MapView({ tenant }: { tenant: number }) {
  const { t } = useI18n();
  const { me } = useSession();
  const toast = useToast();
  const topo = useAsync(() => api.get<Topology>(`/topology${qs({ tenant })}`), [tenant]);
  useLive(["device"], topo.reload);
  useInterval(topo.reload, 60_000);
  const [mode, setMode] = useState<MapMode>("status");
  const [selected, setSelected] = useState<MapSelection | null>(null);
  const [focus, setFocus] = useState<MapFocus | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [saving, setSaving] = useState(false);

  const data = topo.data;
  const shown = useMemo(() => (data && draft ? { ...data, positions: draft.positions } : data), [data, draft]);

  const head = (actions?: React.ReactNode) => (
    <PageHead title={t("map.title")} sub={data && t("map.sub", { n: data.nodes.filter((n) => !n.external).length, m: data.sites.length })}>
      {actions}
    </PageHead>
  );
  if (!data || !shown) {
    return (
      <>
        {head()}
        {topo.error ? <ErrorNote error={topo.error} onRetry={topo.reload} /> : <Loading />}
      </>
    );
  }
  if (!data.nodes.length) {
    return (
      <>
        {head()}
        <Empty
          action={
            me?.can_edit && (
              <Link to="/devices/new" className="btn btn-primary">
                {t("dev.add")}
              </Link>
            )
          }
        >
          {t("map.empty")}
        </Empty>
      </>
    );
  }

  const positionsOf = (saved: Positions) => savedPositions(layout(buildModel(data), saved));
  const hasUtil = data.edges.some((e) => e.util !== null);
  const modes: MapMode[] = hasUtil ? ["status", "util", "latency"] : ["status", "latency"];
  const current = modes.includes(mode) ? mode : "status";
  // What was selected may have gone with the last refresh.
  const open = selected && (selected.kind === "node" ? data.nodes : data.edges).some((x) => x.id === selected.id) ? selected : null;
  const close = () => {
    // Back to where the panel was opened from, for keyboard users.
    const from = open && document.querySelector<SVGElement>(`[data-${open.kind}="${CSS.escape(open.id)}"]`);
    setSelected(null);
    from?.focus();
  };

  const save = async () => {
    const positions = draft!.auto ? {} : positionsOf(draft!.positions);
    setSaving(true);
    try {
      await api.put("/topology/layout", { layout_key: data.layout_key, positions });
      topo.setData({ ...data, positions });
      setDraft(null);
      topo.reload();
      toast(t("map.saved"));
    } catch (e) {
      toast(errText(e, t), "err");
    } finally {
      setSaving(false);
    }
  };

  const actions = draft ? (
    <>
      <button type="button" className="btn btn-quiet" onClick={() => setDraft({ positions: positionsOf({}), auto: true })}>
        {t("map.reset")}
      </button>
      <button type="button" className="btn" onClick={() => setDraft(null)}>
        {t("common.cancel")}
      </button>
      <button type="button" className="btn btn-primary" disabled={saving} onClick={save}>
        {t("map.save")}
      </button>
    </>
  ) : (
    data.can_edit_layout && (
      <button
        type="button"
        className="btn"
        onClick={() => {
          setSelected(null);
          // Every position is pinned, so that moving one device moves no other.
          setDraft({ positions: positionsOf(data.positions), auto: false });
        }}
      >
        <IconArrowsMove />
        {t("map.arrange")}
      </button>
    )
  );

  return (
    <div className="map-page">
      {head(actions)}
      <ErrorNote error={topo.error} onRetry={topo.reload} />
      <div className="map-bar">
        <div className="map-search">
          <Select<string | null>
            aria-label={t("map.search")}
            placeholder={t("map.search")}
            searchable
            value={focus?.id ?? null}
            onChange={(id) => id && setFocus((f) => ({ id, seq: (f?.seq ?? 0) + 1 }))}
            options={data.nodes.filter((n) => !n.external).map((n) => ({ value: n.id, label: `${n.name || n.ip} (${n.ip})` }))}
          />
        </div>
        <Segmented label={t("map.mode")} value={current} onChange={setMode} items={modes.map((id) => ({ id, label: t(`map.mode.${id}`) }))} />
      </div>
      {draft && <p className="map-hint">{t("map.arrangeHint")}</p>}
      <div className={open ? "map-layout with-side" : "map-layout"}>
        <NetworkMap
          topology={shown}
          mode={current}
          editable={draft !== null}
          onSelect={setSelected}
          selected={open}
          focus={focus}
          onMove={(moved) => setDraft((d) => d && { positions: { ...d.positions, ...moved }, auto: false })}
        />
        {open && <MapSidePanel topology={data} selected={open} onClose={close} />}
      </div>
    </div>
  );
}
