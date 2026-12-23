import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { useI18n } from "../../i18n";
import { IconCheck, IconChevronDown } from "../icons";
import { useFloating } from "./floating";
import { stepIndex } from "./listNav";

export type SelectOption<T> = { value: T; label: string; icon?: ReactNode; group?: string };

/**
 * Select is the listbox that replaces native selects. Put `id` in a Field
 * label, or pass aria-label where there is no visible label. Arrows, Home,
 * End, Enter, Esc and typing a label's first letters work as in a native one.
 * Options of one group must be next to each other.
 */
export function Select<T extends string | number | null>({
  id,
  value,
  onChange,
  options,
  placeholder,
  searchable,
  disabled,
  "aria-label": ariaLabel,
}: {
  id?: string;
  value: T;
  onChange: (v: T) => void;
  options: SelectOption<T>[];
  placeholder?: string;
  searchable?: boolean;
  disabled?: boolean;
  "aria-label"?: string;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const button = useRef<HTMLButtonElement>(null);
  const popup = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const typed = useRef({ text: "", at: 0 });
  const uid = useId();
  const listId = `${uid}-list`;
  const optId = (i: number) => `${uid}-opt-${i}`;

  const selected = options.find((o) => o.value === value);
  const needle = query.trim().toLowerCase();
  const shown = needle ? options.filter((o) => `${o.group ?? ""} ${o.label}`.toLowerCase().includes(needle)) : options;

  useFloating(open, button, popup, { matchWidth: true, onDismiss: () => setOpen(false) });
  useEffect(() => {
    if (open) (search.current ?? list.current)?.focus();
  }, [open]);
  useEffect(() => {
    if (open) document.getElementById(optId(active))?.scrollIntoView({ block: "nearest" });
  }, [open, active]);

  const show = (at?: number) => {
    setQuery("");
    setActive(at ?? Math.max(0, options.findIndex((o) => o.value === value)));
    setOpen(true);
  };
  const close = () => {
    setOpen(false);
    button.current?.focus();
  };
  const pick = (o: SelectOption<T> | undefined) => {
    if (!o) return;
    close();
    if (o.value !== value) onChange(o.value);
  };

  const typeAhead = (char: string) => {
    const now = Date.now();
    const text = (now - typed.current.at > 600 ? "" : typed.current.text) + char.toLowerCase();
    typed.current = { text, at: now };
    const i = shown.findIndex((o) => o.label.toLowerCase().startsWith(text));
    if (i >= 0) setActive(i);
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
    if (e.key === "Enter" || (e.key === " " && !searchable)) {
      e.preventDefault();
      pick(shown[active]);
      return;
    }
    // In the search box Home and End move the text cursor.
    const next = searchable && (e.key === "Home" || e.key === "End") ? null : stepIndex(e.key, active, shown.length);
    if (next !== null) {
      e.preventDefault();
      setActive(next);
    } else if (!searchable && e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
      typeAhead(e.key);
    }
  };

  // Consecutive options of one group share a heading.
  const groups: { name?: string; items: { o: SelectOption<T>; i: number }[] }[] = [];
  shown.forEach((o, i) => {
    const last = groups[groups.length - 1];
    if (last && last.name === o.group) last.items.push({ o, i });
    else groups.push({ name: o.group, items: [{ o, i }] });
  });
  const activeId = shown[active] ? optId(active) : undefined;

  return (
    <>
      <button
        ref={button}
        id={id}
        type="button"
        className="select"
        disabled={disabled}
        aria-label={ariaLabel && `${ariaLabel}: ${selected?.label ?? placeholder ?? ""}`}
        // A Field label replaces the button's text as its name; keep the value announced.
        aria-describedby={ariaLabel ? undefined : `${uid}-value`}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => (open ? setOpen(false) : show())}
        onKeyDown={(e) => {
          if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
          e.preventDefault();
          show();
        }}
      >
        {selected?.icon}
        <span id={`${uid}-value`} className={selected ? "select-value" : "select-value select-placeholder"}>{selected?.label ?? placeholder}</span>
        <IconChevronDown />
      </button>
      {open && (
        <div ref={popup} popover="manual" className="float listbox">
          {searchable && (
            <input
              ref={search}
              type="search"
              className="listbox-search"
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-activedescendant={activeId}
              aria-label={t("common.search")}
              placeholder={t("common.search")}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setActive(0);
              }}
              onKeyDown={onKey}
            />
          )}
          <div
            ref={list}
            id={listId}
            role="listbox"
            className="listbox-list"
            aria-label={ariaLabel}
            aria-labelledby={ariaLabel ? undefined : id}
            aria-activedescendant={searchable ? undefined : activeId}
            tabIndex={-1}
            onKeyDown={searchable ? undefined : onKey}
          >
            {groups.map((g) => (
              <div key={g.items[0].i} role={g.name ? "group" : "presentation"} aria-label={g.name}>
                {g.name && (
                  <div className="listbox-group" aria-hidden="true">
                    {g.name}
                  </div>
                )}
                {g.items.map(({ o, i }) => (
                  <div
                    key={String(o.value)}
                    id={optId(i)}
                    role="option"
                    aria-selected={o.value === value}
                    className={i === active ? "option active" : "option"}
                    onPointerMove={() => setActive(i)}
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => pick(o)}
                  >
                    {o.icon}
                    <span className="option-label">{o.label}</span>
                    {o.value === value && <IconCheck />}
                  </div>
                ))}
              </div>
            ))}
          </div>
          {shown.length === 0 && <p className="listbox-empty">{t("common.noMatch")}</p>}
        </div>
      )}
    </>
  );
}
