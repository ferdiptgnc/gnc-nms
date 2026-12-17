// GNC brand tokens. Replace these when GNC supplies its official logo,
// colours and product name; nothing else in the UI hard-codes them.
export const productName = "GNC NMS";
export const logoMark = "GNC";

export const colors = {
  navy: "#0B2545",
  navyDeep: "#081B33",
  accent: "#13A89E",
  accentInk: "#0B7A72",
  surface: "#F2F5F8",
  panel: "#FFFFFF",
  ink: "#15212D",
  muted: "#5A6A7A",
  rule: "#D8E0E7",
};

export const statusColors: Record<string, string> = {
  up: "#1A7F37",
  warning: "#BF8700",
  down: "#CF222E",
  flapping: "#8250DF",
  unreachable: "#6E7781",
  unknown: "#9AA6B2",
};

export const severityColors: Record<string, string> = {
  critical: "#CF222E",
  warning: "#BF8700",
  info: "#0969DA",
};

/** Push tokens into CSS custom properties so styles.css stays brand-free. */
export function applyTheme(): void {
  const root = document.documentElement.style;
  for (const [k, v] of Object.entries(colors)) root.setProperty(`--${k}`, v);
  for (const [k, v] of Object.entries(statusColors)) root.setProperty(`--st-${k}`, v);
  for (const [k, v] of Object.entries(severityColors)) root.setProperty(`--sev-${k}`, v);
  document.title = productName;
}
