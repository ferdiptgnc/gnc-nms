import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import type { Status } from "../../api";
import { Led } from "./Led";

export type StatusItem = { key: string; label: string; value: ReactNode; note?: ReactNode; status?: Status; icon?: ReactNode; href?: string; wide?: boolean };

/**
 * StatusStrip is one panel split into segments. A segment with `href` is a
 * link; a down segment with something in it is tinted.
 */
export function StatusStrip({ items }: { items: StatusItem[] }) {
  return (
    <ul className="strip">
      {items.map((it) => {
        const body = (
          <>
            <span className="strip-label">
              {it.icon ?? (it.status && <Led status={it.status} />)}
              {it.label}
            </span>
            <span className="strip-figure">
              <span className="strip-value">{it.value}</span>
              {it.note && <span className="strip-note">{it.note}</span>}
            </span>
          </>
        );
        const alarm = it.status === "down" && it.value !== 0 && it.value !== "0";
        return (
          <li key={it.key} className={alarm ? "alarm" : it.wide ? "strip-wide" : undefined}>
            {it.href ? (
              <Link to={it.href} className="strip-item">
                {body}
              </Link>
            ) : (
              <div className="strip-item">{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
