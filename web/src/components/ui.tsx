import { createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, type Severity, type Status } from "../api";
import { useI18n, type Key } from "../i18n";
import { reasonText } from "./deviceStatus";
import { IconAlertTriangle, IconBuilding, IconCheck, IconChevronDown, IconX } from "./icons";
import { Led } from "./ui/Led";
import { Menu } from "./ui/Menu";
import { Select } from "./ui/Select";
import { fitTabs } from "./ui/tabsFit";
import { Tooltip } from "./ui/Tooltip";

export { Led, Menu, Tooltip };
export { Breadcrumb } from "./ui/Breadcrumb";
export { Panel } from "./ui/Panel";
export { Segmented } from "./ui/Segmented";
export { Select, type SelectOption } from "./ui/Select";
export { Sparkline } from "./ui/Sparkline";
export { StatusStrip, type StatusItem } from "./ui/StatusStrip";
export type { MenuItem } from "./ui/Menu";

export function StatusBadge({ status, reason }: { status: Status | string; reason?: string }) {
  const { t } = useI18n();
  const why = reasonText({ status_reason: reason }, t);
  return (
    <span className={`status st-${status}`} title={why || undefined}>
      <Led status={status} />
      {t(`status.${status}` as Key)}
    </span>
  );
}

export function SevBadge({ sev }: { sev: Severity | string }) {
  const { t } = useI18n();
  return <span className={`sev sev-${sev}`}>{t(`sev.${sev}` as Key)}</span>;
}

export function PageHead({ title, sub, children }: { title: string; sub?: ReactNode; children?: ReactNode }) {
  return (
    <header className="page-head">
      <div>
        <h1>{title}</h1>
        {sub && <p className="page-sub">{sub}</p>}
      </div>
      {children && <div className="page-actions">{children}</div>}
    </header>
  );
}

export function Empty({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="empty">
      <p>{children}</p>
      {action}
    </div>
  );
}

export function errText(e: unknown, t: (k: Key) => string): string {
  if (e instanceof ApiError) return e.status === 0 ? t("err.network") : e.message;
  return String(e);
}

export function ErrorNote({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  const { t } = useI18n();
  if (!error) return null;
  return (
    <div className="note note-err" role="alert">
      <span>{errText(error, t)}</span>
      {onRetry && (
        <button type="button" className="btn btn-quiet" onClick={onRetry}>
          {t("common.retry")}
        </button>
      )}
    </div>
  );
}

export function Loading() {
  const { t } = useI18n();
  return <p className="loading">{t("common.loading")}</p>;
}

export function Field({ label, help, children, wide, required }: { label: string; help?: string; children: (id: string) => ReactNode; wide?: boolean; required?: boolean }) {
  const id = useId();
  return (
    <div className={wide ? "field field-wide" : "field"}>
      <label htmlFor={id}>
        {label}
        {required && (
          <span className="req" aria-hidden="true">
            {" "}
            *
          </span>
        )}
      </label>
      {children(id)}
      {help && <small>{help}</small>}
    </div>
  );
}

export function Modal({ title, onClose, children, footer, wide }: { title: string; onClose: () => void; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  const ref = useRef<HTMLDialogElement>(null);
  const { t } = useI18n();
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) d.showModal();
    return () => d?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className={wide ? "modal modal-wide" : "modal"}
      aria-label={title}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      <header>
        <h2>{title}</h2>
        <Tooltip label={t("common.close")}>
          <button type="button" className="icon-btn" aria-label={t("common.close")} onClick={onClose}>
            <IconX size={18} />
          </button>
        </Tooltip>
      </header>
      <div className="modal-body">{children}</div>
      {footer && <footer>{footer}</footer>}
    </dialog>
  );
}

/** ConfirmDelete asks before deleting name; resolves via onConfirm. */
export function ConfirmDelete({ name, onConfirm, onClose }: { name: string; onConfirm: () => Promise<void>; onClose: () => void }) {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  return (
    <Modal
      title={t("common.delete")}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-quiet" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button
            type="button"
            className="btn btn-danger"
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              try {
                await onConfirm();
                onClose();
              } catch (e) {
                setErr(e);
                setBusy(false);
              }
            }}
          >
            {t("common.delete")}
          </button>
        </>
      }
    >
      <p>{t("common.confirmDelete", { name })}</p>
      <ErrorNote error={err} />
    </Modal>
  );
}

/** Tabs never scroll: those that do not fit move into a "More" menu. */
export function Tabs<T extends string>({ value, onChange, items }: { value: T; onChange: (v: T) => void; items: { id: T; label: string; icon?: ReactNode; count?: number }[] }) {
  const { t } = useI18n();
  const bar = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const more = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(items.length);

  // Overflowing tabs stay in the DOM, hidden, so their widths remain known.
  const measure = useCallback(() => {
    if (!bar.current || !list.current || !more.current) return;
    const widths = Array.from(list.current.children, (el) => el.getBoundingClientRect().width);
    const gap = parseFloat(getComputedStyle(bar.current).columnGap) || 0;
    setVisible(fitTabs(widths, bar.current.getBoundingClientRect().width, more.current.getBoundingClientRect().width, gap).visible);
  }, []);
  useLayoutEffect(measure);
  useEffect(() => {
    const size = new ResizeObserver(measure);
    size.observe(bar.current!);
    // Tab widths change once the web font has loaded.
    void document.fonts.ready.then(measure);
    return () => size.disconnect();
  }, [measure]);

  const rest = items.slice(visible);
  const current = rest.find((it) => it.id === value);
  return (
    <div ref={bar} className="tabs">
      <div ref={list} className="tab-list" role="tablist">
        {items.map((it, i) => (
          <button
            key={it.id}
            type="button"
            role="tab"
            aria-selected={value === it.id}
            className={`tab${value === it.id ? " on" : ""}${i >= visible ? " tab-hidden" : ""}`}
            onClick={() => onChange(it.id)}
          >
            {it.icon}
            {it.label}
            {it.count !== undefined && <span className="tab-count">{it.count}</span>}
          </button>
        ))}
      </div>
      <div ref={more} className={rest.length ? "tab-more" : "tab-more tab-hidden"}>
        <Menu
          className={current ? "tab on" : "tab"}
          // When the selected tab is in the menu, the button names it. It is
          // always as wide as the longest name it could show (drawn by CSS, so
          // the text is not in the DOM twice): a width that followed the
          // selection would change what fits, and that would change it back.
          trigger={
            <span className="tab-more-labels">
              <span>
                {current ? current.label : t("common.more")}
                <IconChevronDown />
              </span>
              {[t("common.more"), ...items.map((it) => it.label)].map((label, i) => (
                <span key={i} className="tab-more-ghost" data-label={label} aria-hidden="true" />
              ))}
            </span>
          }
          items={rest.map((it) => ({
            label: it.count === undefined ? it.label : `${it.label} (${it.count})`,
            icon: it.id === value ? <IconCheck /> : undefined,
            onSelect: () => onChange(it.id),
          }))}
        />
      </div>
    </div>
  );
}

// ---- toasts ----

type Toast = { id: number; text: string; kind: "ok" | "err" };
const ToastContext = createContext<(text: string, kind?: Toast["kind"]) => void>(() => {});

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<Toast[]>([]);
  const push = useCallback((text: string, kind: Toast["kind"] = "ok") => {
    const id = Date.now() + Math.random();
    setItems((xs) => [...xs, { id, text, kind }]);
    window.setTimeout(() => setItems((xs) => xs.filter((x) => x.id !== id)), 4000);
  }, []);
  return (
    <ToastContext.Provider value={push}>
      {children}
      <div className="toasts" role="status" aria-live="polite">
        {items.map((x) => (
          <div key={x.id} className={`toast toast-${x.kind}`}>
            {x.text}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export const useToast = () => useContext(ToastContext);

/** TenantSelect lets staff choose the tenant a new object belongs to. 0 means none yet. */
export function TenantSelect({ id, value, onChange, tenants }: { id: string; value: number; onChange: (v: number) => void; tenants: { id: number; name: string }[] }) {
  const { t } = useI18n();
  return (
    <Select
      id={id}
      value={value}
      placeholder={t("common.pickTenant")}
      searchable={tenants.length > 8}
      options={tenants.map((x) => ({ value: x.id, label: x.name, icon: <IconBuilding /> }))}
      onChange={onChange}
    />
  );
}

/**
 * The foot of a dialog form: why it cannot be saved yet, next to the buttons.
 * A disabled button points at the reason with aria-describedby={reasonId}.
 */
export function FormActions({ reason, reasonId, children }: { reason?: string | null; reasonId?: string; children: ReactNode }) {
  return (
    <div className="form-actions">
      {reason && (
        <p id={reasonId} className="dfoot-reason">
          <IconAlertTriangle />
          {reason}
        </p>
      )}
      {children}
    </div>
  );
}
