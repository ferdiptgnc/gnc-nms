// What the status of a device says beyond its word: why, and for how long.
import type { Device, Event } from "../api";
import type { Key } from "../i18n";

/**
 * reasonText is the translated status reason, or "" when there is none. A
 * parent outside the viewer's scope is described, never named. Pass staff
 * when the viewer is GNC staff, for whom such a parent is only another
 * customer's, with its name if they may see it.
 */
export function reasonText(
  device: { status_reason?: string; parent_outside_scope?: boolean },
  t: (k: Key, vars?: Record<string, string>) => string,
  staff?: { parent?: string },
): string {
  const reason = device.status_reason;
  if (!reason) return "";
  if (staff && reason === "parent_down" && device.parent_outside_scope) {
    return staff.parent ? t("reason.parent_other_named", { name: staff.parent }) : t("reason.parent_other");
  }
  const key = reason === "parent_down" && device.parent_outside_scope ? "reason.parent_outside" : `reason.${reason}`;
  const why = t(key as Key);
  return why.startsWith("reason.") ? "" : why;
}

/** The status an event moved the device into; flapping_end leaves whichever it has now. */
const BEGINS: Record<string, string> = {
  became_up: "up", became_down: "down", became_warning: "warning", unreachable: "unreachable",
  flapping_start: "flapping", flapping_end: "",
};

/**
 * statusSeconds is how long the device has had its status, from the newest
 * status event (events come newest first). An up device without one has been
 * up as long as it has run. Null where neither says.
 */
export function statusSeconds(device: Pick<Device, "status" | "uptime_s">, events: Event[], now = Date.now()): number | null {
  const e = events.find((x) => x.kind in BEGINS);
  if (!e) return device.status === "up" && device.uptime_s ? device.uptime_s : null;
  if (BEGINS[e.kind] && BEGINS[e.kind] !== device.status) return null;
  return (now - Date.parse(e.created_at)) / 1000;
}
