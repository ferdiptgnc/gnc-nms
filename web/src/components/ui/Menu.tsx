import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { useFloating } from "./floating";
import { stepIndex } from "./listNav";
import { Tooltip } from "./Tooltip";

export type MenuItem = { label: string; icon?: ReactNode; onSelect: () => void; danger?: boolean };

/**
 * Menu is a button that opens a list of actions. `trigger` is the button's
 * content; an icon-only trigger must pass `label`, which names it and shows as
 * its tooltip.
 */
export function Menu({ trigger, items, label, className = "btn" }: { trigger: ReactNode; items: MenuItem[]; label?: string; className?: string }) {
  // The index focused on opening; null while closed.
  const [start, setStart] = useState<number | null>(null);
  const open = start !== null;
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const id = useId();
  useFloating(open, button, list, { align: "end", onDismiss: () => setStart(null) });

  const entries = () => Array.from(list.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? []);
  useEffect(() => {
    if (start !== null) entries()[start]?.focus();
  }, [start]);

  const close = () => {
    setStart(null);
    button.current?.focus();
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      // Handled here so a surrounding dialog stays open.
      e.preventDefault();
      e.stopPropagation();
      close();
      return;
    }
    if (e.key === "Tab") {
      close();
      return;
    }
    const all = entries();
    const next = stepIndex(e.key, all.indexOf(document.activeElement as HTMLButtonElement), all.length);
    if (next === null) return;
    e.preventDefault();
    all[next].focus();
  };

  const opener = (
    <button
      ref={button}
      type="button"
      className={className}
      aria-label={label}
      aria-haspopup="menu"
      aria-expanded={open}
      aria-controls={open ? id : undefined}
      onClick={() => setStart(open ? null : 0)}
      onKeyDown={(e) => {
        if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
        e.preventDefault();
        setStart(e.key === "ArrowDown" ? 0 : items.length - 1);
      }}
    >
      {trigger}
    </button>
  );

  return (
    <>
      {label ? (
        <Tooltip label={label} off={open}>
          {opener}
        </Tooltip>
      ) : (
        opener
      )}
      {open && (
        <div ref={list} id={id} role="menu" aria-label={label} popover="manual" className="float menu" onKeyDown={onKey}>
          {items.map((it, i) => (
            <button
              key={i}
              type="button"
              role="menuitem"
              tabIndex={-1}
              className={it.danger ? "menu-item danger" : "menu-item"}
              onClick={() => {
                close();
                it.onSelect();
              }}
            >
              {it.icon}
              {it.label}
            </button>
          ))}
        </div>
      )}
    </>
  );
}
