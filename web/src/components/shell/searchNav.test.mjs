// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { flattenResults, moveSelection } from "./searchNav.ts";

test("moveSelection wraps around both ends", () => {
  assert.equal(moveSelection(0, -1, 5), 4);
  assert.equal(moveSelection(4, 1, 5), 0);
  assert.equal(moveSelection(1, 1, 5), 2);
});

test("moveSelection selects nothing in an empty list", () => {
  assert.equal(moveSelection(0, 1, 0), -1);
});

test("flattenResults orders devices, clients, then tenants, with their pages", () => {
  const flat = flattenResults({
    tenants: [{ id: 3, name: "CV Contoh" }],
    clients: [{ id: 7, device_id: 12, mac: "3c:22:fb:00:00:01", ip: "10.0.0.9", name: "laptop", device_name: "r1" }],
    devices: [{ id: 12, hostname: "r1", ip: "10.0.0.1", status: "up", tenant_name: "CV Contoh", location: "" }],
  });
  assert.deepEqual(flat, [
    { group: "devices", index: 0, href: "/devices/12" },
    { group: "clients", index: 0, href: "/clients?q=3c:22:fb:00:00:01" },
    { group: "tenants", index: 0, href: "/devices?tenant=3" },
  ]);
});
