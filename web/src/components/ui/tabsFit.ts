/**
 * fitTabs says how many leading tabs stay in the tab bar. `gap` is the space
 * between tabs and before the More button. When the tabs do not all fit, the
 * rest go into that menu, so room for its button is kept with a little slack
 * (strictly less than): sub-pixel widths must never clip it. moreWidth must not
 * depend on the result, or measuring again could flip it back and forth.
 */
export function fitTabs(widths: number[], available: number, moreWidth: number, gap = 0): { visible: number } {
  const all = widths.reduce((a, b) => a + b, 0) + gap * Math.max(0, widths.length - 1);
  if (all <= available) return { visible: widths.length };
  let used = moreWidth;
  let visible = 0;
  while (visible < widths.length && used + widths[visible] + gap < available) used += widths[visible++] + gap;
  return { visible };
}
