// GNC brand tokens, as defined in DESIGN.md (the source of truth). Replace
// the product name and accent when GNC supplies its official identity;
// nothing else in the UI hard-codes them.
export const productName = "GNC NMS";
export const logoMark = "GNC";

export const colors = {
  page: "#EAEEF1", // app background (aluminium)
  surface: "#FBFDFE", // tables, forms
  line: "#CED3D7", // 1px rules and edges
  lineSoft: "#E3E7EA", // rules between table rows
  lineStrong: "#B4BABF", // input borders, hovered outlines
  sunken: "#F3F5F7", // table heads, disabled fields, row hover
  hover: "#DFE4E8", // hover fill of quiet controls
  ink: "#1A1F24",
  muted: "#5E646A",
  rack: "#202327", // faceplates and the navigation rail
  jack: "#0D1012", // port openings
  rackInk: "#CCD2D7",
  rackMuted: "#94999E",
  label: "#FAFAFA", // label-maker strips
  accent: "#007E73", // primary actions, focus (GNC teal)
  accentInk: "#006B62", // link text and accent hover
};

/** Bright LED tones, drawn on the dark rack. */
export const ledColors: Record<string, string> = {
  up: "#4BC957",
  warning: "#FAB72A",
  down: "#F54842",
  flapping: "#E652A3",
  unreachable: "#36383B",
  unknown: "#82878C",
};

/** Darker text tones of the same states, for light surfaces (≥ 4.5:1 on page). */
export const statusColors: Record<string, string> = {
  up: "#27762F",
  warning: "#8C5D00",
  down: "#BE2323",
  flapping: "#A42C71",
  unreachable: "#5E646A",
  unknown: "#5E646A",
};

export const severityColors: Record<string, string> = {
  critical: statusColors.down,
  warning: statusColors.warning,
  info: "#006C9D",
};

/** Push tokens into CSS custom properties so styles.css stays brand-free. */
export function applyTheme(): void {
  const root = document.documentElement.style;
  for (const [k, v] of Object.entries(colors)) root.setProperty(`--${k}`, v);
  for (const [k, v] of Object.entries(ledColors)) root.setProperty(`--led-${k}`, v);
  for (const [k, v] of Object.entries(statusColors)) root.setProperty(`--st-${k}`, v);
  for (const [k, v] of Object.entries(severityColors)) root.setProperty(`--sev-${k}`, v);
  document.title = productName;
}
