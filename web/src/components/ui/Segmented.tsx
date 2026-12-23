import type { Status } from "../../api";
import { Led } from "./Led";

/** Segmented picks one of a few views or filters. `label` names the group. */
export function Segmented<T extends string>({
  value,
  onChange,
  items,
  label,
}: {
  value: T;
  onChange: (v: T) => void;
  items: { id: T; label: string; count?: number; status?: Status }[];
  label?: string;
}) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {items.map((it) => (
        <button key={it.id} type="button" className={value === it.id ? "on" : undefined} aria-pressed={value === it.id} onClick={() => onChange(it.id)}>
          {it.status && <Led status={it.status} />}
          {it.label}
          {it.count !== undefined && <span className="count">{it.count}</span>}
        </button>
      ))}
    </div>
  );
}
