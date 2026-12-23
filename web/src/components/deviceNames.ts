// How the vendor and system ids of the drivers (internal/vendor) are written.
// Filtering and saving keep the raw ids.

const VENDORS: Record<string, string> = {
  aruba: "Aruba", cisco: "Cisco", fortinet: "Fortinet", generic: "Generic", mikrotik: "MikroTik", ruijie: "Ruijie",
};

const SYSTEMS: Record<string, string> = {
  "aruba-instant": "Instant", arubaos: "ArubaOS", "arubaos-cx": "ArubaOS-CX", fortios: "FortiOS",
  // The fallback driver: it does not know the system.
  generic: "",
  ios: "IOS", iosxe: "IOS XE", iosxr: "IOS XR", nxos: "NX-OS", rgos: "RGOS", routeros: "RouterOS",
};

export const vendorName = (id: string): string => VENDORS[id] ?? id;

export const osName = (id: string): string => SYSTEMS[id] ?? id;

/** "FortiOS 7.2.8": the system's name, then the version without the name again, a leading "v" or a build suffix. */
export function systemName(os: string, version: string): string {
  const name = osName(os);
  let v = version.trim();
  if (name && v.toLowerCase().startsWith(`${name.toLowerCase()} `)) v = v.slice(name.length + 1);
  v = v
    .replace(/,\s*build.*$/i, "")
    // "7.14.3 (stable)", but not the brackets inside "15.2(7)E6".
    .replace(/\s+\([^)]*\)$/, "")
    .replace(/^v(?=\d)/i, "");
  return [name, v].filter(Boolean).join(" ");
}
