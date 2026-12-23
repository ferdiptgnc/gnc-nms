// GNC brand tokens, as defined in DESIGN.md (the source of truth). Replace
// the product name and accent when GNC supplies its official identity;
// nothing else in the UI hard-codes them.
export const productName = "GNC NMS";
export const productTagline = "Network monitoring";

export const colors = {
  page: "#F3F5F8",
  surface: "#FFFFFF", // panels, controls, tables
  line: "#E3E8EE", // panel border and rules
  lineSoft: "#EEF1F5", // rules between table rows
  lineStrong: "#CBD2DC", // control borders
  sunken: "#F9FAFB", // table heads, disabled fields, row hover
  hover: "#EEF1F5", // hover fill of quiet controls
  ink: "#101828",
  ink2: "#344054",
  muted: "#5E6B7D",
  nav: "#0B2545", // navigation rail (GNC navy)
  navOn: "#173A63", // the current page on the rail
  navInk: "#D5DEEA",
  navMuted: "#8FA2BF",
  navAccent: "#2CC5B5", // icon of the current page
  accent: "#0B7A72", // primary actions, focus (GNC teal)
  accentInk: "#0B7A72", // link text
  accentHover: "#09655F",
  // Dark faceplate of the current shell and dashboard; goes when they are redrawn.
  rack: "#202327",
  jack: "#0D1012",
  rackInk: "#CCD2D7",
  rackMuted: "#94999E",
  label: "#FAFAFA",
};

/** Bright status tones for dots, rings and bars. Never for text. */
export const ledColors: Record<string, string> = {
  up: "#17B26A",
  warning: "#F79009",
  down: "#D92D20",
  flapping: "#DD2590",
  unreachable: "#98A2B3",
  unknown: "#98A2B3",
};

/** Text tones of the same states, for light surfaces (≥ 4.5:1 on page). */
export const statusColors: Record<string, string> = {
  up: "#067647",
  warning: "#B54708",
  down: "#B42318",
  flapping: "#C11574",
  unreachable: "#475467",
  unknown: "#475467",
};

/** Tinted row and badge backgrounds behind statusColors text. */
export const statusBgColors: Record<string, string> = {
  down: "#FEF3F2",
  warning: "#FFFAEB",
};

export const severityColors: Record<string, string> = {
  critical: statusColors.down,
  warning: statusColors.warning,
  info: "#175CD3",
};

/** Chart series, in this order (another order fails the palette check). */
export const seriesColors = ["#257de0", "#f47230", "#00b894", "#6a4ce2", "#ee7fac"];

/** The port faceplate of a device page: its dark face and the port states on it. */
export const faceColors = {
  bg: "#1D2939",
  text: "#D0D5DD",
  low: "#D1FADF", lowLine: "#6CE9A6", lowInk: "#054F31",
  mid: "#75E0A7", midLine: "#32D583", midInk: "#053321",
  high: "#FEC84B", highLine: "#F79009", highInk: "#4E1D09",
  crit: "#D92D20", critLine: "#F97066", critInk: "#FFFFFF",
  down: "#EAECF0", downLine: "#CBD2DC", downInk: "#475467",
  adminLine: "#98A2B3",
  unknown: "#FFFFFF", unknownInk: "#344054",
};

/** The dark NOC screen. */
export const nocColors = {
  page: "#07111F",
  surface: "#0F1E33",
  line: "#1C2F4B",
  ink: "#E6EDF7",
  muted: "#8EA3BF",
  // Light text tones of the same status colours.
  up: "#75E0A7",
  warning: "#FEC84B",
  down: "#FDA29B",
  unreachable: "#98A2B3",
  series1: "#338ced",
  series2: "#e76624",
};

/** Push tokens into CSS custom properties so the CSS stays brand-free. */
export function applyTheme(): void {
  const root = document.documentElement.style;
  for (const [k, v] of Object.entries(colors)) root.setProperty(`--${k}`, v);
  for (const [k, v] of Object.entries(ledColors)) root.setProperty(`--led-${k}`, v);
  for (const [k, v] of Object.entries(statusColors)) root.setProperty(`--st-${k}`, v);
  for (const [k, v] of Object.entries(severityColors)) root.setProperty(`--sev-${k}`, v);
  for (const [k, v] of Object.entries(statusBgColors)) root.setProperty(`--st-bg-${k}`, v);
  for (const [k, v] of Object.entries(nocColors)) root.setProperty(`--noc-${k}`, v);
  for (const [k, v] of Object.entries(faceColors)) root.setProperty(`--face-${k}`, v);
  seriesColors.forEach((v, i) => root.setProperty(`--series-${i + 1}`, v));
  document.title = productName;
}
