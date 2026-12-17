// UI smoke test against a running dev stack (scripts/dev-stack.sh):
// logs in, visits Dashboard, Devices, DeviceDetail and Alerts, saves
// screenshots to .dev/screens/ and fails on console errors or if the
// device table does not show the five simulated devices.
//
//   node scripts/ui-smoke.mjs [base-url]
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const { chromium } = require("playwright");

const base = process.argv[2] ?? "http://127.0.0.1:8080";
const out = join(dirname(fileURLToPath(import.meta.url)), "..", ".dev", "screens");
mkdirSync(out, { recursive: true });
const SIMULATED = ["cisco-core-01", "mikrotik-edge-01", "ruijie-dist-01", "fortigate-hq-01", "aruba-ap-lobby"];

const errors = [];
const browser = await chromium.launch();
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, locale: "id-ID" });
  const page = await ctx.newPage();
  // The session probe before login answers 401 by design; anything else counts.
  const expected = (m) => m.text().includes("401") && m.location().url.endsWith("/api/v1/me");
  page.on("console", (m) => m.type() === "error" && !expected(m) && errors.push(`console: ${m.text()} (${m.location().url})`));
  page.on("pageerror", (e) => errors.push(`pageerror: ${e.message}`));
  const shot = (name) => page.screenshot({ path: join(out, `${name}.png`), fullPage: true });

  await page.goto(base);
  await page.getByLabel("E-mail").fill(process.env.GNC_ADMIN_EMAIL ?? "admin@gnc.local");
  await page.getByLabel("Kata sandi").fill(process.env.GNC_ADMIN_PASSWORD ?? "gnc-admin-123");
  await shot("01-login");
  await page.getByRole("button", { name: "Masuk" }).click();

  await page.getByRole("heading", { name: "Ringkasan jaringan" }).waitFor();
  await page.locator(".ribbon span").first().waitFor();
  await page.waitForTimeout(800);
  await shot("02-dashboard");

  await page.getByRole("link", { name: "Perangkat", exact: true }).click();
  await page.getByRole("heading", { name: "Perangkat", level: 1 }).waitFor();
  await page.locator(".table-wrap table tbody tr").first().waitFor();
  const table = await page.locator(".table-wrap table tbody").innerText();
  const missing = SIMULATED.filter((h) => !table.includes(h));
  if (missing.length) throw new Error(`device table is missing ${missing.join(", ")}`);
  await shot("03-devices");

  await page.getByRole("link", { name: "mikrotik-edge-01" }).click();
  await page.getByRole("heading", { name: "mikrotik-edge-01" }).waitFor();
  await page.locator(".chart").first().waitFor();
  await page.waitForTimeout(1500);
  await shot("04-device-graphs");

  await page.getByRole("tab", { name: /Port/ }).click();
  await page.locator(".ports table tbody tr").first().waitFor();
  await page.locator(".ports .linkish").first().click();
  await page.locator(".port-chart .chart").first().waitFor();
  await page.waitForTimeout(1500);
  await shot("05-device-ports");

  await page.getByRole("link", { name: /^Alert( \d+)?$/ }).click();
  await page.getByRole("heading", { name: "Alert" }).waitFor();
  await page.waitForTimeout(500);
  await shot("06-alerts");

  const phone = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1, storageState: await ctx.storageState() });
  const mp = await phone.newPage();
  mp.on("console", (m) => m.type() === "error" && errors.push(`console(mobile): ${m.text()}`));
  await mp.goto(base);
  await mp.locator(".ribbon span").first().waitFor();
  await mp.waitForTimeout(800);
  await mp.screenshot({ path: join(out, "07-dashboard-mobile.png"), fullPage: true });
} finally {
  await browser.close();
}

if (errors.length) {
  console.error(errors.join("\n"));
  process.exit(1);
}
console.log(`ui smoke ok: screenshots in ${out}`);
