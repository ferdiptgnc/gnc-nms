// Keyboard navigation of the global search results, kept free of React and the
// DOM so it can be tested with node --test.
import type { SearchResult } from "../../api";

export type SearchGroup = keyof SearchResult;
export type FlatResult = { group: SearchGroup; index: number; href: string };

/** flattenResults lists the results in the order shown: devices, clients, tenants. */
export function flattenResults(r: SearchResult): FlatResult[] {
  return [
    ...r.devices.map((d, index): FlatResult => ({ group: "devices", index, href: `/devices/${d.id}` })),
    // A MAC is hex and colons, all of which a query string takes as they are.
    ...r.clients.map((c, index): FlatResult => ({ group: "clients", index, href: `/clients?q=${c.mac}` })),
    ...r.tenants.map((x, index): FlatResult => ({ group: "tenants", index, href: `/devices?tenant=${x.id}` })),
  ];
}

/** moveSelection steps through total results, wrapping around; -1 when there are none. */
export function moveSelection(current: number, delta: 1 | -1, total: number): number {
  return total === 0 ? -1 : (current + delta + total) % total;
}
