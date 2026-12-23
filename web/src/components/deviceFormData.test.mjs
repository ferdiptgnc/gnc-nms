// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { parentOptions, parseTags, prefillFromQuery, saveBlockReason, scanBlockReason } from "./deviceFormData.ts";
import { id } from "../i18n/id.ts";

const t = (k) => id[k] ?? k;
const q = (s) => new URLSearchParams(s);
const value = (over = {}) => ({ tenant_id: 3, ip: "10.0.0.5", ...over });
const dev = (i, tenant_id, tenant_name, hostname) => ({ id: i, tenant_id, tenant_name, hostname, ip: `10.0.0.${i}` });
const devices = [dev(1, 2, "PT Zeta", "core-z"), dev(2, 1, "CV Alfa", "sw-b"), dev(3, 1, "CV Alfa", "sw-a"), dev(4, 2, "PT Zeta", "ap-z")];
const me = (role) => ({ user: { role } });

test("prefillFromQuery reads ip, hostname, tenant and parent", () => {
  assert.deepEqual(prefillFromQuery(q("?ip=10.0.0.5&hostname=sw-x&tenant=3&parent=9")), { ip: "10.0.0.5", hostname: "sw-x", tenant_id: 3, parent_id: 9 });
  assert.deepEqual(prefillFromQuery(q("")), {});
});

test("prefillFromQuery ignores what is not a valid value", () => {
  for (const ip of ["10.0.0.256", "10.0.0", "sw-x", "10.0.0.5/24", "1:2"]) assert.equal(prefillFromQuery(q(`ip=${ip}`)).ip, undefined, ip);
  assert.equal(prefillFromQuery(q("ip=2001:db8::1")).ip, "2001:db8::1");
  assert.deepEqual(prefillFromQuery(q("tenant=abc&parent=-2")), {});
});

test("saveBlockReason asks for the tenant before the IP", () => {
  assert.equal(saveBlockReason(value({ tenant_id: 0, ip: "" }), t), "Pilih pelanggan dulu untuk menyimpan.");
  assert.equal(saveBlockReason(value({ ip: "  " }), t), "Isi alamat IP dulu untuk menyimpan.");
  assert.equal(saveBlockReason(value(), t), null);
});

test("scanBlockReason asks for tenant, subnet, then a credential", () => {
  assert.equal(scanBlockReason(0, "", [], t), "Pilih pelanggan dulu untuk memindai.");
  assert.equal(scanBlockReason(1, " ", [], t), "Isi subnet dulu untuk memindai.");
  assert.equal(scanBlockReason(1, "10.0.0.0/24", [], t), "Pilih minimal satu kredensial dulu untuk memindai.");
  assert.equal(scanBlockReason(1, "10.0.0.0/24", [7], t), null);
});

test("parentOptions never shows another tenant's devices to a tenant admin", () => {
  const got = parentOptions(devices, me("tenant_admin"), 1);
  assert.deepEqual(got.map((o) => o.value), [3, 2]);
  assert.ok(got.every((o) => o.group === undefined));
  assert.deepEqual(parentOptions(devices, me("tenant_admin"), 1, 3).map((o) => o.value), [2]);
});

test("parentOptions groups every tenant's devices for a platform admin", () => {
  const got = parentOptions(devices, me("platform_admin"), 1, 2);
  assert.deepEqual(got.map((o) => [o.group, o.value]), [["CV Alfa", 3], ["PT Zeta", 4], ["PT Zeta", 1]]);
  assert.equal(got[0].label, "sw-a (10.0.0.3)");
});

test("parseTags trims, splits on commas and drops repeats", () => {
  assert.deepEqual(parseTags(["core"], " pop-bekasi, core ,,"), ["core", "pop-bekasi"]);
});
