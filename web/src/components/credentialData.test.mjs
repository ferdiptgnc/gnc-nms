// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { ROUTEROS_SETUP, credentialKind, pinState, pinText } from "./credentialData.ts";
import { id } from "../i18n/id.ts";

const t = (k, vars) => {
  const s = id[k] ?? k;
  return vars ? s.replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m)) : s;
};
const base = { id: 1, tenant_id: 1, name: "x", created_at: "" };

test("the kind of a credential names its protocol, mode and port", () => {
  assert.equal(credentialKind({ ...base, version: "2c" }, t), "SNMP v2c");
  assert.equal(credentialKind({ ...base, kind: "routeros", tls_mode: "tls_pinned", port: 8729 }, t), "RouterOS API (TLS, port 8729)");
  assert.equal(credentialKind({ ...base, kind: "routeros", tls_mode: "plain", port: 8728 }, t), "RouterOS API (plain, port 8728)");
});

test("the router setup guide is the five commands, exactly", () => {
  assert.deepEqual(ROUTEROS_SETUP.split("\n"), [
    "/certificate add name=gnc-api common-name=gnc-api days-valid=3650 key-size=2048",
    "/certificate sign gnc-api",
    "/ip service set api-ssl certificate=gnc-api address=<IP-server-GNC>/32 disabled=no",
    "/user group add name=gnc-ro policy=read,api",
    "/user add name=gnc-nms group=gnc-ro address=<IP-server-GNC>/32 password=<sandi-kuat>",
  ]);
});

test("a pin is shown as its first eight bytes", () => {
  assert.equal(pinText("3fa29c015d77e0b4" + "ab".repeat(24)), "3F:A2:9C:01:5D:77:E0:B4…");
  assert.equal(pinText(""), "");
});

test("the pin line of a device follows the chosen credential's mode", () => {
  const tls = { id: 1, tls_mode: "tls_pinned" }, plain = { id: 2, tls_mode: "plain" };
  const creds = [tls, plain];
  assert.equal(pinState(creds, 1, "ab".repeat(32)), "pinned");
  assert.equal(pinState(creds, 1, ""), "unpinned");
  // Plain mode has no certificate: whatever pin is stored, there is none to reset.
  assert.equal(pinState(creds, 2, "ab".repeat(32)), "plain");
  assert.equal(pinState(creds, 2, ""), "plain");
  // Not loaded yet, or no credential chosen: as before.
  assert.equal(pinState(undefined, 2, ""), "unpinned");
  assert.equal(pinState(creds, null, "ab".repeat(32)), "pinned");
});
