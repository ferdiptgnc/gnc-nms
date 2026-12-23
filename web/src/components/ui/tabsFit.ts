/**
 * fitTabs says how many leading tabs stay in the tab bar. When they do not all
 * fit, the rest go into a "More" menu, so room for its button is kept with a
 * little slack (strictly less than): sub-pixel widths must never clip it.
 */
export function fitTabs(widths: number[], available: number, moreWidth: number): { visible: number } {
  if (widths.reduce((a, b) => a + b, 0) <= available) return { visible: widths.length };
  let used = moreWidth;
  let visible = 0;
  while (visible < widths.length && used + widths[visible] < available) used += widths[visible++];
  return { visible };
}
