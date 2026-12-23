/** stepIndex is the arrow, Home and End key movement of a list of n options; null for other keys. */
export function stepIndex(key: string, i: number, n: number): number | null {
  if (n === 0) return null;
  if (key === "ArrowDown") return (i + 1) % n;
  if (key === "ArrowUp") return (i - 1 + n) % n;
  if (key === "Home") return 0;
  if (key === "End") return n - 1;
  return null;
}
