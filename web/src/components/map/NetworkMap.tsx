// The network map (spec 12.1): site boxes, devices with a status ring and the
// links between them, as SVG with pan and zoom. `compact` is the panel on the
// overview: fitted, not editable and without its own zoom, so that the page
// still scrolls over it.
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import type { Topology } from "../../api";
import { useI18n, type Key } from "../../i18n";
import { IconAccessPoint, IconArrowsMaximize, IconMinus, IconPlus, IconRouter, IconServer2, IconShieldLock, IconWorld } from "../icons";
import { Tooltip } from "../ui";
import {
  buildModel, collapse, edgeLabel, edgeStyle, edgeWidth, layout, nodeName, nodeRing, siteLabel, siteNodeId, visibleGraph,
  type MapEdge, type MapMode, type MapNode, type Pos, type Positions,
} from "./mapModel";

export type MapSelection = { kind: "node" | "edge"; id: string };
/** Ask the map to centre and mark a device; bump seq to ask again. */
export type MapFocus = { id: string; seq: number };

type View = { x: number; y: number; k: number };
type Bounds = { x: number; y: number; w: number; h: number };

const MAX_FIT = 1.25;
const MAX_ZOOM = 3;
/** Past this many times the fitted zoom, the sites in view open up. */
const EXPAND_ZOOM = 1.5;
const FIT_PAD = 24;
/** Below this zoom node names cannot be read. */
const READABLE = 0.6;

function deviceIcon(n: MapNode) {
  if (n.external) return IconWorld;
  const text = `${n.name} ${n.model}`.toLowerCase();
  const vendor = n.vendor.toLowerCase();
  if (vendor.startsWith("forti") || /forti|firewall|(^|[-_ ])fw([-_ 0-9]|$)/.test(text)) return IconShieldLock;
  if (/(^|[-_ ])ap([-_ 0-9]|$)|access.?point/.test(text)) return IconAccessPoint;
  if (/(^|[-_ ])(sw|switch|dist|agg|core)([-_ 0-9]|$)|catalyst/.test(text)) return IconServer2;
  return IconRouter;
}

function fitView(b: Bounds, width: number, height: number): View {
  const k = Math.min((width - FIT_PAD * 2) / b.w, (height - FIT_PAD * 2) / b.h, MAX_FIT);
  return { k, x: width / 2 - (b.x + b.w / 2) * k, y: height / 2 - (b.y + b.h / 2) * k };
}

export function NetworkMap({
  topology: given,
  mode,
  editable,
  onSelect,
  compact,
  selected,
  focus,
  onMove,
}: {
  topology: Topology;
  mode: MapMode;
  editable: boolean;
  onSelect: (s: MapSelection | null) => void;
  compact?: boolean;
  selected?: MapSelection | null;
  focus?: MapFocus | null;
  /** While editable: the nodes that were dragged, at their new positions. */
  onMove?: (moved: Positions) => void;
}) {
  const { t } = useI18n();
  const canvas = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [view, setView] = useState<View | null>(null);
  const [opened, setOpened] = useState<Set<string>>(() => new Set());
  const moved = useRef(false); // the user panned or zoomed: stop refitting
  const gesture = useRef<{ x: number; y: number; view: View; nodes: Positions | null; active: boolean } | null>(null);
  const dragged = useRef(false);
  const edit = editable && !compact;

  // The overview never draws unmonitored neighbours; the map page decides for itself.
  const topology = useMemo(() => (compact ? visibleGraph(given, false) : given), [given, compact]);
  const model = useMemo(() => buildModel(topology), [topology]);
  const full = useMemo(() => layout(model, topology.positions), [model, topology.positions]);

  const bounds = useMemo<Bounds>(() => {
    const rects = [...full.boxes, ...full.nodes.map((n) => ({ x: full.pos[n.id][0] - 66, y: full.pos[n.id][1] - 30, w: 132, h: 90 }))];
    if (!rects.length) return { x: 0, y: 0, w: 1, h: 1 };
    const x = Math.min(...rects.map((r) => r.x));
    const y = Math.min(...rects.map((r) => r.y));
    return { x, y, w: Math.max(...rects.map((r) => r.x + r.w)) - x, h: Math.max(...rects.map((r) => r.y + r.h)) - y };
  }, [full]);

  useEffect(() => {
    const el = canvas.current!;
    const ro = new ResizeObserver(() => setSize({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const fitted = size.w > 0 && size.h > 0 ? fitView(bounds, size.w, size.h) : null;
  const fitK = fitted?.k ?? 1;
  // Until the user moves it, the map follows its size and content. Not while
  // arranging: it would shift under a drag.
  useEffect(() => {
    if (fitted && (!view || (!moved.current && !edit))) setView(fitted);
  }, [bounds, size.w, size.h]);

  const v = view ?? { x: 0, y: 0, k: 1 };
  // Text is scaled back against the view, so that it has the same size on
  // screen at every zoom: a fitted map would shrink it below reading size.
  const upright = 1 / v.k;

  const expanded = new Set(opened);
  if (view && v.k >= fitK * EXPAND_ZOOM) {
    for (const b of full.boxes) {
      const inView = b.x * v.k + v.x < size.w && (b.x + b.w) * v.k + v.x > 0 && b.y * v.k + v.y < size.h && (b.y + b.h) * v.k + v.y > 0;
      if (inView) expanded.add(b.key);
    }
  }
  const shown = edit ? full : collapse(full, undefined, expanded);
  const anyCollapsed = shown.nodes.some((n) => n.collapsed);

  const zoomAt = (factor: number, cx = size.w / 2, cy = size.h / 2) => {
    moved.current = true;
    setView((cur) => {
      if (!cur) return cur;
      const k = Math.min(MAX_ZOOM, Math.max(Math.min(fitK, 0.4) * 0.6, cur.k * factor));
      return { k, x: cx - ((cx - cur.x) / cur.k) * k, y: cy - ((cy - cur.y) / cur.k) * k };
    });
  };
  const pan = (dx: number, dy: number) => {
    moved.current = true;
    setView((cur) => cur && { ...cur, x: cur.x + dx, y: cur.y + dy });
  };
  const fit = () => {
    moved.current = false;
    setOpened(new Set());
    if (fitted) setView(fitted);
  };
  const centreOn = (p: Pos, k: number) => {
    moved.current = true;
    setView({ k, x: size.w / 2 - p[0] * k, y: size.h / 2 - p[1] * k });
  };

  // A mouse wheel and a pinch zoom; a trackpad's two-finger scroll pans.
  const wheel = useRef((_: WheelEvent) => {});
  wheel.current = (e: WheelEvent) => {
    e.preventDefault();
    const r = canvas.current!.getBoundingClientRect();
    const trackpadScroll = !e.ctrlKey && e.deltaMode === 0 && (e.deltaX !== 0 || Math.abs(e.deltaY) < 50);
    if (trackpadScroll) pan(-e.deltaX, -e.deltaY);
    else zoomAt(Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : e.deltaMode === 0 ? 0.002 : 0.05)), e.clientX - r.left, e.clientY - r.top);
  };
  useEffect(() => {
    if (compact) return;
    const el = canvas.current!;
    const on = (e: WheelEvent) => wheel.current(e);
    el.addEventListener("wheel", on, { passive: false });
    return () => el.removeEventListener("wheel", on);
  }, [compact]);

  useEffect(() => {
    if (!focus || !view) return;
    const at = full.pos[focus.id];
    if (!at) return;
    const site = full.sites.find((s) => s.nodes.includes(focus.id));
    if (site) setOpened((cur) => new Set(cur).add(site.key));
    centreOn(at, Math.max(fitK, 1));
    requestAnimationFrame(() => canvas.current?.querySelector<SVGElement>(`[data-node="${CSS.escape(focus.id)}"]`)?.focus({ preventScroll: true }));
  }, [focus?.seq]);

  const startGesture = (e: ReactPointerEvent, ids: string[] | null) => {
    if (compact || e.button !== 0 || !view) return;
    dragged.current = false;
    const nodes = ids && edit ? Object.fromEntries(ids.map((id) => [id, full.pos[id]])) : null;
    gesture.current = { x: e.clientX, y: e.clientY, view, nodes, active: false };
    e.stopPropagation();
  };
  const onPointerMove = (e: ReactPointerEvent) => {
    const g = gesture.current;
    if (!g) return;
    if (!e.buttons) return endGesture(); // released where the map could not see it
    const dx = e.clientX - g.x;
    const dy = e.clientY - g.y;
    if (!g.active) {
      if (Math.hypot(dx, dy) < 4) return;
      g.active = true;
      dragged.current = true;
      canvas.current!.setPointerCapture(e.pointerId);
    }
    moved.current = true;
    if (!g.nodes) setView({ ...g.view, x: g.view.x + dx, y: g.view.y + dy });
    else onMove?.(shift(g.nodes, dx / g.view.k, dy / g.view.k));
  };
  const endGesture = () => {
    gesture.current = null;
  };

  const canvasKey = (e: ReactKeyboardEvent) => {
    if (e.key === "Escape") return onSelect(null);
    if (compact || e.ctrlKey || e.metaKey || e.altKey) return;
    const step = ARROWS[e.key];
    if (step) pan(-step[0] * 60, -step[1] * 60);
    else if (e.key === "+" || e.key === "=") zoomAt(1.25);
    else if (e.key === "-") zoomAt(0.8);
    else if (e.key === "0") fit();
    else return;
    e.preventDefault();
  };

  /** Keys on a node or a site name: Enter and Space act, arrows move while arranging. */
  const itemKey = (e: ReactKeyboardEvent, act: (() => void) | null, ids: string[] | null) => {
    if ((e.key === "Enter" || e.key === " ") && act) {
      dragged.current = false; // the last drag does not swallow a key
      act();
    } else if (edit && ids && ARROWS[e.key]) {
      const d = e.shiftKey ? 1 : 10;
      onMove?.(shift(Object.fromEntries(ids.map((id) => [id, full.pos[id]])), ARROWS[e.key][0] * d, ARROWS[e.key][1] * d));
    } else return;
    e.preventDefault();
    e.stopPropagation();
  };

  /** Keyboard focus brings an item outside the view into it. */
  const reveal = (el: Element, p: Pos) => {
    if (compact || !el.matches(":focus-visible")) return;
    const x = p[0] * v.k + v.x;
    const y = p[1] * v.k + v.y;
    if (x < 30 || y < 30 || x > size.w - 30 || y > size.h - 50) centreOn(p, v.k);
  };

  const byId = new Map(shown.nodes.map((n) => [n.id, n]));

  // Opening or folding a site (click, Enter or zoom) removes the node that had
  // focus. Focus goes on to what took its place, not back to the page.
  const focused = useRef<string | null>(null);
  useLayoutEffect(() => {
    const id = focused.current;
    if (!id || byId.has(id)) return;
    focused.current = null;
    const site = full.boxes.find((b) => siteNodeId(b.key) === id);
    // A site's first device is its topmost, then leftmost: the one a large
    // site is opened at.
    const next = site
      ? [...site.nodes].sort((a, b) => full.pos[a][1] - full.pos[b][1] || full.pos[a][0] - full.pos[b][0])[0]
      : siteNodeId(full.sites.find((s) => s.nodes.includes(id))?.key ?? "");
    const el = canvas.current!.querySelector<SVGElement>(`[data-node="${CSS.escape(next)}"]`);
    (el ?? canvas.current!).focus({ preventScroll: true });
  });
  /** Screen pixels from a node to the nearest one beside it, on the same line of names. */
  const room = (n: MapNode) => {
    const [x, y] = shown.pos[n.id];
    let least = Infinity;
    for (const o of shown.nodes) {
      const [ox, oy] = shown.pos[o.id];
      if (o.id !== n.id && Math.abs(oy - y) * v.k < 30) least = Math.min(least, Math.abs(ox - x) * v.k);
    }
    return least;
  };
  const label = (n: MapNode) => (n.external ? t("map.external") : n.name || n.ip);
  const statusWord = (s: string) => t(`status.${s}` as Key);

  /** The line under a node's name, so that no state is told by colour alone. */
  const note = (n: MapNode): string => {
    if (n.unmonitored) return t("nb.unmonitored");
    const parts: string[] = [];
    if (n.collapsed) parts.push(t("map.devices", { n: n.count }));
    const silent = n.status === "down" || n.status === "unreachable";
    if (mode === "latency" && !n.external && (n.collapsed || !silent)) parts.push(n.rtt_ms > 0 ? `${n.rtt_ms < 1 ? "<1" : Math.round(n.rtt_ms)} ms` : t("map.noData"));
    if (n.external ? n.status === "down" : n.status !== "up") parts.push(statusWord(n.status));
    return parts.join(", ");
  };

  const activate = (n: MapNode) => {
    if (dragged.current) return;
    if (!n.collapsed) return onSelect({ kind: "node", id: n.id });
    const b = full.boxes.find((x) => siteNodeId(x.key) === n.id)!;
    focused.current = n.id; // not every browser focuses what is clicked
    setOpened((cur) => new Set(cur).add(b.key));
    if (compact) return;
    // A large site does not fit at a readable size: show its top instead.
    const all = fitView(b, size.w, size.h);
    if (all.k >= READABLE) {
      moved.current = true;
      setView(all);
    } else {
      const top = b.nodes.map((id) => full.pos[id]).reduce((a, p) => (p[1] < a[1] ? p : a));
      centreOn([top[0], top[1] + size.h / 3 / READABLE], READABLE);
    }
  };

  const edgeName = (e: MapEdge) => {
    const parts = [t("map.edge", { a: label(byId.get(e.from)!), b: label(byId.get(e.to)!) })];
    const ports = e.count > 1 ? null : edgeLabel(e, 1);
    if (ports) parts.push(ports);
    const style = edgeStyle(e, mode);
    if (e.status !== "up") parts.push(t(`map.link.${e.status}` as Key));
    if (style.label) parts.push(style.label);
    return parts.join(", ");
  };

  return (
    <div className={`map${compact ? " map-compact" : ""}${edit ? " map-editing" : ""}`}>
      <div
        ref={canvas}
        className="map-canvas"
        role="group"
        aria-label={compact ? t("map.title") : t("map.canvas")}
        tabIndex={compact ? undefined : 0}
        onKeyDown={canvasKey}
        onPointerDown={(e) => startGesture(e, null)}
        onPointerMove={onPointerMove}
        onPointerUp={endGesture}
        onPointerCancel={endGesture}
        // The browser scrolls a clipped box to show a focused child; the view does that itself.
        onScroll={(e) => e.currentTarget.scrollTo(0, 0)}
      >
        {view && (
          <svg width={size.w} height={size.h}>
            <g transform={`translate(${v.x} ${v.y}) scale(${v.k})`}>
              {shown.boxes.map((b) => (
                <g key={b.key} className="map-site">
                  <rect x={b.x} y={b.y} width={b.w} height={b.h} rx={10} onPointerDown={edit ? (e) => startGesture(e, b.nodes) : undefined} />
                </g>
              ))}
              {shown.edges.map((e) => {
                const a = shown.pos[e.from];
                const b = shown.pos[e.to];
                const style = edgeStyle(e, mode);
                const on = selected?.kind === "edge" && selected.id === e.id;
                return (
                  <line
                    key={e.id}
                    className={on ? "map-link on" : "map-link"}
                    x1={a[0]}
                    y1={a[1]}
                    x2={b[0]}
                    y2={b[1]}
                    stroke={style.color}
                    strokeWidth={edgeWidth(e, on)}
                    strokeDasharray={style.dashed ? "6 5" : undefined}
                  />
                );
              })}
              {shown.boxes.map((b) => {
                // Inside the box, which shrinks with the view while the text does not.
                const name = siteLabel(b.label, byId.get(b.nodes[0])?.tenant_name ?? "", (b.w - 24) * v.k);
                return (
                  <g key={b.key} className="map-site">
                    <text
                      transform={`translate(${b.x + 12} ${b.y + 20}) scale(${upright})`}
                      {...(edit && {
                        tabIndex: 0,
                        role: "button",
                        "aria-label": t("map.moveSite", { site: b.label }),
                        onPointerDown: (e: ReactPointerEvent) => startGesture(e, b.nodes),
                        onKeyDown: (e: ReactKeyboardEvent) => itemKey(e, null, b.nodes),
                      })}
                    >
                      {name !== b.label && <title>{b.label}</title>}
                      {name}
                    </text>
                  </g>
                );
              })}
              {shown.nodes.map((n) => {
                const p = shown.pos[n.id];
                const ring = nodeRing(n, mode);
                const Icon = deviceIcon(n);
                const under = note(n);
                const scale = anyCollapsed && (n.collapsed || n.external) ? Math.max(1, 1 / v.k) : 1;
                const on = (selected?.kind === "node" && selected.id === n.id) || focus?.id === n.id;
                return (
                  <g
                    key={n.id}
                    data-node={n.id}
                    className={`map-node${n.status === "down" ? " is-down" : ""}${n.external ? " is-external" : ""}${n.unmonitored ? " is-unmonitored" : ""}${on ? " on" : ""}`}
                    transform={`translate(${p[0]} ${p[1]}) scale(${scale})`}
                    onPointerDown={(e) => startGesture(e, edit ? [n.id] : null)}
                    onFocus={(e) => {
                      focused.current = n.id;
                      reveal(e.currentTarget, p);
                    }}
                    onBlur={(e) => {
                      // A node that is being removed blurs too; only one that
                      // is still there afterwards has really lost focus.
                      const el = e.currentTarget;
                      queueMicrotask(() => {
                        if (el.isConnected && focused.current === n.id) focused.current = null;
                      });
                    }}
                    {...(n.external && !edit
                      ? { role: "img", "aria-label": [label(n), under].filter(Boolean).join(", ") }
                      : {
                          tabIndex: 0,
                          role: "button",
                          "aria-label": n.collapsed
                            ? t("map.expand", { site: n.name, n: n.count, status: statusWord(n.status) })
                            : [label(n), n.unmonitored ? under : statusWord(n.status), mode === "latency" && !n.unmonitored ? under : ""].filter(Boolean).join(", "),
                          onClick: n.external ? undefined : () => activate(n),
                          onKeyDown: (e: ReactKeyboardEvent) => itemKey(e, n.external ? null : () => activate(n), [n.id]),
                        })}
                  >
                    <title>{label(n)}</title>
                    <circle className="map-halo" r={28} />
                    <circle className="map-disc" r={20} stroke={`var(--led-${ring.tone})`} strokeWidth={ring.width} strokeDasharray={ring.dash || undefined} />
                    {n.unmonitored ? null : n.collapsed ? (
                      <text className="map-count" y={5}>
                        {n.count}
                      </text>
                    ) : (
                      <Icon x={-10} y={-10} size={20} />
                    )}
                    {/* Hung just under the ring, the lines a fixed distance apart on screen. */}
                    <g transform={`translate(0 22) scale(${upright / scale})`}>
                      <text className="map-name" y={16}>
                        {nodeName(label(n), room(n))}
                      </text>
                      {under && (
                        <text className="map-note" y={30}>
                          {under}
                        </text>
                      )}
                    </g>
                  </g>
                );
              })}
              {shown.edges.map((e) => {
                const a = shown.pos[e.from];
                const b = shown.pos[e.to];
                const style = edgeStyle(e, mode);
                const len = Math.hypot(b[0] - a[0], b[1] - a[1]);
                // Stops short of both nodes, which stay clickable.
                const cut = Math.min(34 / (len || 1), 0.45);
                // The overview has no place for link details: its links are not buttons.
                const open = compact || e.count > 1 ? undefined : () => !dragged.current && onSelect({ kind: "edge", id: e.id });
                // The overview and lines between collapsed sites have no port names.
                const ports = compact || e.count > 1 ? null : edgeLabel(e, 1);
                const hoverOnly = ports !== null && edgeLabel(e, v.k) === null;
                return (
                  <g
                    key={e.id}
                    data-edge={e.id}
                    className={open ? "map-edge" : "map-edge is-static"}
                    {...(open && {
                      tabIndex: 0,
                      role: "button",
                      "aria-label": edgeName(e),
                      onClick: open,
                      onKeyDown: (k: ReactKeyboardEvent) => itemKey(k, open, null),
                    })}
                  >
                    <title>{`${edgeName(e)} (${e.kind === "parent" ? t("map.parentLink") : e.kind.toUpperCase()})`}</title>
                    <line x1={a[0] + (b[0] - a[0]) * cut} y1={a[1] + (b[1] - a[1]) * cut} x2={b[0] - (b[0] - a[0]) * cut} y2={b[1] - (b[1] - a[1]) * cut} />
                    {style.label && (
                      <g transform={`translate(${(a[0] + b[0]) / 2} ${(a[1] + b[1]) / 2}) scale(${upright})`}>
                        <rect x={-19} y={-10} width={38} height={20} rx={10} stroke={style.color} />
                        <text y={4}>{style.label}</text>
                      </g>
                    )}
                    {ports && (
                      <g className={hoverOnly ? "map-ports is-hover" : "map-ports"} transform={`translate(${(a[0] + b[0]) / 2} ${(a[1] + b[1]) / 2}) scale(${upright})`}>
                        <text y={style.label ? 23 : -7}>{ports}</text>
                      </g>
                    )}
                  </g>
                );
              })}
            </g>
          </svg>
        )}
        {!compact && (
          <div className="map-zoom" onPointerDown={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
            <Tooltip label={t("map.zoomIn")}>
              <button type="button" className="btn" aria-label={t("map.zoomIn")} onClick={() => zoomAt(1.25)}>
                <IconPlus />
              </button>
            </Tooltip>
            <Tooltip label={t("map.zoomOut")}>
              <button type="button" className="btn" aria-label={t("map.zoomOut")} onClick={() => zoomAt(0.8)}>
                <IconMinus />
              </button>
            </Tooltip>
            <button type="button" className="btn" onClick={fit}>
              <IconArrowsMaximize />
              {t("map.fit")}
            </button>
          </div>
        )}
      </div>
      <Legend mode={mode} />
    </div>
  );
}

const ARROWS: Record<string, Pos> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };

function shift(from: Positions, dx: number, dy: number): Positions {
  return Object.fromEntries(Object.entries(from).map(([id, p]) => [id, [Math.round(p[0] + dx), Math.round(p[1] + dy)] as Pos]));
}

/** A sample of each ring or line that the mode uses. */
function Legend({ mode }: { mode: MapMode }) {
  const { t } = useI18n();
  const ring = (status: string, text: string, rtt = 0) => {
    const r = nodeRing({ status, rtt_ms: rtt, external: false, collapsed: false, unmonitored: false }, rtt ? "latency" : "status");
    return (
      <li key={text}>
        <svg width="18" height="18" aria-hidden="true">
          <circle cx="9" cy="9" r="6" fill="none" stroke={`var(--led-${r.tone})`} strokeWidth={r.width * 0.8} strokeDasharray={r.dash || undefined} />
        </svg>
        {text}
      </li>
    );
  };
  const line = (color: string, text: string, dashed = false, width = 2.5) => (
    <li key={text}>
      <svg width="20" height="8" aria-hidden="true">
        <line x1="0" y1="4" x2="20" y2="4" stroke={color} strokeWidth={width} strokeDasharray={dashed ? "5 3" : undefined} />
      </svg>
      {text}
    </li>
  );
  return (
    <ul className="map-legend" aria-label={t("map.legend")}>
      {mode === "status" && ["up", "warning", "down", "unreachable", "unknown"].map((s) => ring(s, t(`status.${s}` as Key)))}
      {mode === "latency" && [
        ring("up", t("map.legend.lat.low"), 1),
        ring("up", t("map.legend.lat.mid"), 20),
        ring("up", t("map.legend.lat.high"), 99),
        ring("unknown", t("map.legend.lat.none")),
      ]}
      {mode === "util" && [
        line("var(--led-up)", t("map.legend.util.low")),
        line("var(--led-warning)", t("map.legend.util.mid")),
        line("var(--led-down)", t("map.legend.util.high")),
        line("var(--led-unreachable)", t("map.legend.util.none")),
      ]}
      {mode !== "util" && line("var(--navMuted)", t("map.parentLink"), false, 1.5)}
      {mode !== "util" && line("var(--navMuted)", t("map.physicalLink"), false, 3.5)}
      {line("var(--led-unreachable)", t("map.linkDown"), true)}
    </ul>
  );
}
