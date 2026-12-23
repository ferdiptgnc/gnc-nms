import type { Status } from "../../api";

/** The status dot. Pass `label` when no status word is shown next to it. */
export function Led({ status, label }: { status: Status | string; label?: string }) {
  return label ? <span className={`led led-${status}`} role="img" aria-label={label} /> : <span className={`led led-${status}`} aria-hidden="true" />;
}
