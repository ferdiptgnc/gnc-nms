import { cloneElement, isValidElement, useEffect, useId, useRef, useState, type ReactElement, type ReactNode } from "react";
import { useFloating } from "./floating";

/** Tooltip shows label on hover and keyboard focus; Esc or a click hides it. */
export function Tooltip({ label, children, off = false, above = false }: { label: ReactNode; children: ReactNode; off?: boolean; above?: boolean }) {
  const [hover, setOpen] = useState(false);
  const open = hover && !off;
  const anchor = useRef<HTMLSpanElement>(null);
  const tip = useRef<HTMLSpanElement>(null);
  const timer = useRef(0);
  const id = useId();
  useFloating(open, anchor, tip, { align: "center", preferAbove: above });
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const show = () => {
    window.clearTimeout(timer.current);
    setOpen(true);
  };
  const hide = () => {
    window.clearTimeout(timer.current);
    setOpen(false);
  };
  // A short delay lets the pointer cross the gap onto the tooltip itself.
  const leave = () => {
    timer.current = window.setTimeout(hide, 120);
  };
  // Not repeated as a description when it is already the control's name.
  let child = children;
  if (isValidElement(children)) {
    const el = children as ReactElement<{ "aria-label"?: string; "aria-describedby"?: string }>;
    if (open && el.props["aria-label"] !== label) child = cloneElement(el, { "aria-describedby": id });
  }
  return (
    <span
      ref={anchor}
      className="tip-anchor"
      onPointerEnter={show}
      onPointerLeave={leave}
      onFocus={(e) => e.target.matches(":focus-visible") && show()}
      onBlur={hide}
      onClick={hide}
      onKeyDown={(e) => e.key === "Escape" && hide()}
    >
      {child}
      {open && (
        <span ref={tip} id={id} role="tooltip" popover="manual" className="float tip">
          {label}
        </span>
      )}
    </span>
  );
}
