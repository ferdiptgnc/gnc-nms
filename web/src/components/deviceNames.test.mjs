// Run with: npm test (node --test with TypeScript type stripping).
import { test } from "node:test";
import assert from "node:assert/strict";
import { osName, systemName, vendorName } from "./deviceNames.ts";

test("vendorName writes every vendor id the drivers emit", () => {
  assert.deepEqual(["aruba", "cisco", "mikrotik", "ruijie", "fortinet", "generic"].map(vendorName), ["Aruba", "Cisco", "MikroTik", "Ruijie", "Fortinet", "Generic"]);
});

test("osName writes every OS id the drivers emit", () => {
  const ids = ["routeros", "rgos", "fortios", "aruba-instant", "arubaos", "arubaos-cx", "ios", "iosxe", "iosxr", "nxos"];
  assert.deepEqual(ids.map(osName), ["RouterOS", "RGOS", "FortiOS", "Instant", "ArubaOS", "ArubaOS-CX", "IOS", "IOS XE", "IOS XR", "NX-OS"]);
  // The fallback driver knows no system, so it names none.
  assert.equal(osName("generic"), "");
});

test("unknown ids stay as they are", () => {
  for (const x of ["juniper", "junos", ""]) {
    assert.equal(vendorName(x), x);
    assert.equal(osName(x), x);
  }
});

test("systemName drops a repeated OS name and the build suffix", () => {
  assert.equal(systemName("fortios", "v7.2.8,build1639,240313 (GA.M)"), "FortiOS 7.2.8");
  assert.equal(systemName("rgos", "RGOS 11.4(1)B12P20"), "RGOS 11.4(1)B12P20");
  assert.equal(systemName("routeros", "7.14.3 (stable)"), "RouterOS 7.14.3");
  assert.equal(systemName("aruba-instant", "8.10.0.6"), "Instant 8.10.0.6");
  assert.equal(systemName("iosxe", "17.3.4"), "IOS XE 17.3.4");
  // Cisco's brackets are part of the version.
  assert.equal(systemName("ios", "15.2(7)E6"), "IOS 15.2(7)E6");
});

test("systemName works with either part missing", () => {
  assert.equal(systemName("generic", "2.1"), "2.1");
  assert.equal(systemName("", "v2"), "2");
  assert.equal(systemName("junos", "21.4R3"), "junos 21.4R3");
  assert.equal(systemName("routeros", ""), "RouterOS");
  assert.equal(systemName("", ""), "");
});
