import { useEffect, useLayoutEffect, useRef, type RefObject } from "react";

const GAP = 6;
const EDGE = 8;

/**
 * useFloating places a popover="manual" element next to its anchor. The
 * popover lives in the top layer, so tables, panels and dialogs never clip it.
 * It opens below, or above when there is more room there (preferAbove turns
 * that round), and onDismiss runs
 * when the pointer goes down outside both.
 */
export function useFloating(
  open: boolean,
  anchor: RefObject<HTMLElement | null>,
  popup: RefObject<HTMLElement | null>,
  { align = "start", matchWidth = false, preferAbove = false, onDismiss }: {
    align?: "start" | "end" | "center"; matchWidth?: boolean; preferAbove?: boolean; onDismiss?: () => void;
  } = {},
): void {
  const dismiss = useRef(onDismiss);
  useEffect(() => {
    dismiss.current = onDismiss;
  });
  useLayoutEffect(() => {
    const a = anchor.current;
    const p = popup.current;
    if (!open || !a || !p) return;
    if (!p.matches(":popover-open")) p.showPopover();
    const place = () => {
      const r = a.getBoundingClientRect();
      if (matchWidth) p.style.minWidth = `${r.width}px`;
      // Measuring lifts the height limit, which would lose a list's scroll position.
      const scrolled = [p, ...p.querySelectorAll<HTMLElement>("*")].filter((el) => el.scrollTop > 0).map((el) => [el, el.scrollTop] as const);
      p.style.maxHeight = "";
      const below = window.innerHeight - r.bottom - GAP - EDGE;
      const above = r.top - GAP - EDGE;
      const up = preferAbove ? p.offsetHeight <= above || above > below : p.offsetHeight > below && above > below;
      p.style.maxHeight = `${Math.max(120, up ? above : below)}px`;
      const w = p.offsetWidth;
      const x = align === "end" ? r.right - w : align === "center" ? r.left + (r.width - w) / 2 : r.left;
      p.style.left = `${Math.max(EDGE, Math.min(x, window.innerWidth - w - EDGE))}px`;
      p.style.top = `${up ? r.top - GAP - p.offsetHeight : r.bottom + GAP}px`;
      for (const [el, top] of scrolled) el.scrollTop = top;
    };
    place();
    // Scrolling the popup's own list does not move the anchor.
    const scroll = (e: Event) => {
      if (!(e.target instanceof Node && p.contains(e.target))) place();
    };
    const outside = (e: PointerEvent) => {
      const t = e.target as Node;
      if (!a.contains(t) && !p.contains(t)) dismiss.current?.();
    };
    // Searching a list changes its height, which moves a popup opened upwards.
    const size = new ResizeObserver(place);
    size.observe(p);
    window.addEventListener("resize", place);
    window.addEventListener("scroll", scroll, true);
    document.addEventListener("pointerdown", outside, true);
    return () => {
      size.disconnect();
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", scroll, true);
      document.removeEventListener("pointerdown", outside, true);
    };
  }, [open, anchor, popup, align, matchWidth, preferAbove]);
}
