// UI smoke test against a running dev stack (scripts/dev-stack.sh):
// logs in, visits Dashboard, Devices, DeviceDetail (sensor strip, faceplate,
// graphs, Tabel, ports),
// Alerts, SNMP pollers and the ready-made rules of the demo tenant, the
// clients read from the fake router (Kredensial, the Klien tab and its DHCP
// pools, the pinned certificate, Cari klien, the pool alert), the neighbours of
// the core switch, the network map and the NOC wall screen, then saves
// every page, the availability and capacity reports and NOC screen 3 included, at 1920x1080
// and 1366x768 (page-<name>-<size>.png, the map in Utilisasi mode as
// page-map-util-<size>.png), and checks what a customer viewer must
// not see, another customer's availability included;
// saves screenshots to .dev/screens/ and fails on console errors or if the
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

// Hours since scripts/dev-metrics.py wrote the demo history, from its marker
// sample; 0 (fresh) when the marker cannot be read.
async function demoHistoryAge() {
  try {
    const query = new URLSearchParams({ "match[]": 'gnc_dev_history{kind="forecast"}', start: String(Math.floor(Date.now() / 1000) - 400 * 86400) });
    const res = await fetch(`http://127.0.0.1:8428/api/v1/export?${query}`);
    if (!res.ok) return 0;
    const stamps = (await res.text()).split("\n").filter(Boolean).flatMap((line) => JSON.parse(line).timestamps);
    return stamps.length ? (Date.now() - Math.min(...stamps)) / 3_600_000 : 0;
  } catch {
    return 0;
  }
}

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

  // Waits until the Tabel tab of the open device lists every text, reloading
  // the page every 5 s (a new device's first poll lands within its interval).
  async function waitForTables(host, texts) {
    const deadline = Date.now() + 150_000;
    for (;;) {
      const tab = page.getByRole("tab", { name: /Tabel/ });
      if (await tab.count()) {
        await tab.click();
        const rows = await page.locator(".ptables").innerText();
        if (texts.every((t) => rows.includes(t))) return;
      }
      if (Date.now() > deadline) throw new Error(`the Tabel tab of ${host} never showed ${texts.join(", ")}`);
      await page.waitForTimeout(5000);
      await page.reload();
      await page.getByRole("heading", { name: host }).waitFor();
    }
  }

  // Reloads the page every 5 s, for up to 30 s unless told longer, until the
  // locator shows: what a collector stores is not pushed to every page.
  async function waitReloading(locator, what, timeout = 30_000) {
    const deadline = Date.now() + timeout;
    for (;;) {
      try {
        await locator.first().waitFor({ timeout: 5000 });
        return;
      } catch (e) {
        if (Date.now() > deadline) throw new Error(`${what} never showed`, { cause: e });
        await page.reload();
      }
    }
  }
  const cell = (name) => page.getByRole("cell", { name, exact: true });
  const rowWith = (name) => page.getByRole("row").filter({ has: cell(name) });

  await page.goto(base);
  await page.getByLabel("E-mail").fill(process.env.GNC_ADMIN_EMAIL ?? "admin@gnc.local");
  await page.getByLabel("Kata sandi").fill(process.env.GNC_ADMIN_PASSWORD ?? "gnc-admin-123");
  await shot("01-login");
  await page.getByRole("button", { name: "Masuk" }).click();

  await page.getByRole("heading", { name: "Ringkasan jaringan" }).waitFor();
  // The month's availability has its own segment and panel (stage 2b).
  await page.locator(".strip-label", { hasText: /^Ketersediaan / }).waitFor();
  const sla = page.getByRole("region", { name: /^Ketersediaan per pelanggan/ });
  await sla.locator(".avail-table tbody tr").first().waitFor();
  for (const name of ["Pelanggan", /^1 sampai \d+ /, "Tercapai", "Total down"]) await sla.getByRole("columnheader", { name }).waitFor();
  await sla.getByRole("link", { name: "Laporan SLA", exact: true }).waitFor();
  // The strip's five other segments, the map panel and the alerts to act on.
  for (const label of ["Down", "Tak terjangkau", "Peringatan", "Up", "Alert aktif"]) {
    await page.locator(".strip-label", { hasText: label }).waitFor();
  }
  await page.getByRole("region", { name: "Peta jaringan", exact: true }).locator(".map-node", { hasText: "cisco-core-01" }).waitFor();
  await page.getByRole("region", { name: /^Perlu tindakan/ }).locator(".act").first().waitFor();
  // The capacity forecast of the synthetic history (scripts/dev-metrics.py).
  await page.getByRole("region", { name: /^Prediksi kapasitas/ }).locator(".fc-row", { hasText: "pool-tamu" }).waitFor();
  const noc = await page.getByRole("link", { name: "Mode layar NOC" }).getAttribute("href");
  if (noc !== "/noc") throw new Error(`Mode layar NOC points to ${noc} with no customer selected`);
  await page.waitForTimeout(800);
  await shot("02-dashboard");
  // The shell at the two widths the design is checked at.
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(500);
    await page.screenshot({ path: join(out, `shell-${width}x${height}.png`) });
  }
  await page.setViewportSize({ width: 1440, height: 900 });

  await page.getByRole("navigation", { name: "Menu" }).getByRole("link", { name: "Perangkat", exact: true }).click();
  await page.getByRole("heading", { name: "Perangkat", level: 1 }).waitFor();
  await page.locator(".dtable tbody tr").first().waitFor();
  const table = await page.locator(".dtable tbody").innerText();
  const missing = SIMULATED.filter((h) => !table.includes(h));
  if (missing.length) throw new Error(`device table is missing ${missing.join(", ")}`);
  // The status is written out in every row, not only shown by a colour.
  for (const row of await page.locator(".dtable tbody tr").allInnerTexts()) {
    if (!/^\s*(Up|Down|Peringatan|Flapping|Tak terjangkau|Belum dipoll)\b/.test(row)) throw new Error(`a device row has no status word: ${row}`);
  }
  // Vendors and systems are written by name, not by the drivers' ids.
  const names = await page.locator(".dtable tbody").innerText();
  for (const text of ["MikroTik", "Fortinet", "IOS XE", "Instant 8", "FortiOS 7"]) {
    if (!names.includes(text)) throw new Error(`the device table never says ${text}`);
  }
  if (/aruba-instant|iosxe|rgos RGOS|,build/.test(names)) throw new Error("the device table shows a raw system id");
  // Neighbours are matched by what GNC NMS already knows of the other devices,
  // and the first collection of a fresh stack may run before it knows all of
  // them. Every device has its name by now, so "Polling sekarang" on each, which
  // also collects its neighbours, settles them without waiting for the schedule.
  const polled = await (await ctx.request.get(`${base}/api/v1/devices`)).json();
  for (const d of polled.filter((d) => SIMULATED.includes(d.hostname))) {
    // Refused while the scheduled poll of that device is still running.
    for (let tries = 1; ; tries++) {
      const res = await ctx.request.post(`${base}/api/v1/devices/${d.id}/poll`);
      if (res.ok()) break;
      if (tries === 10) throw new Error(`polling ${d.hostname} failed: ${res.status()} ${await res.text()}`);
      await page.waitForTimeout(2000);
    }
  }
  await page.waitForTimeout(800);
  await shot("03-devices");
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(300);
    await page.screenshot({ path: join(out, `devices-${width}x${height}.png`) });
  }
  await page.setViewportSize({ width: 1440, height: 900 });

  // With no customer picked, the add form says why it cannot save yet.
  await page.getByRole("link", { name: "Tambah perangkat", exact: true }).click();
  await page.getByRole("heading", { name: "Tambah perangkat", level: 1 }).waitFor();
  for (const name of ["Satu perangkat", "Pindai subnet"]) await page.getByRole("tab", { name, exact: true }).waitFor();
  await page.getByText("Pilih pelanggan dulu untuk menyimpan.", { exact: true }).waitFor();
  const save = page.getByRole("button", { name: "Tambah perangkat", exact: true });
  if (!(await save.isDisabled())) throw new Error("the add form can be saved without a customer");
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(300);
    await page.screenshot({ path: join(out, `add-device-${width}x${height}.png`), fullPage: true });
  }
  // From 1280px up every section keeps its explanation beside a two-column grid.
  for (const width of [1280, 1366, 1440, 1920]) {
    await page.setViewportSize({ width, height: 768 });
    await page.waitForTimeout(300);
    const intro = await page.locator(".dsec-intro").first().boundingBox();
    const ip = await page.getByLabel("Alamat IP").boundingBox();
    const name = await page.getByLabel("Nama", { exact: true }).boundingBox();
    if (intro.x + intro.width > ip.x) throw new Error(`at ${width}px the explanation sits above the fields`);
    if (Math.abs(ip.y - name.y) > 2) throw new Error(`at ${width}px the fields are in one column`);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  // The customer is picked with the keyboard; the reason then asks for the IP.
  await page.getByRole("button", { name: "Pelanggan", exact: true }).focus();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await page.getByText("Isi alamat IP dulu untuk menyimpan.", { exact: true }).waitFor();
  await page.getByLabel("Alamat IP").fill("10.10.0.1");
  await page.getByText("UDP 161 dari server GNC NMS ke 10.10.0.1", { exact: true }).waitFor();
  if (await save.isDisabled()) throw new Error("the add form cannot be saved with a customer and an IP");
  await page.getByRole("tab", { name: "Pindai subnet", exact: true }).click();
  await page.getByRole("button", { name: "Mulai pemindaian" }).waitFor();
  await page.getByText(/dulu untuk memindai\./).waitFor();
  await page.screenshot({ path: join(out, "add-device-scan.png"), fullPage: true });
  await page.getByRole("navigation", { name: "Jejak halaman" }).getByRole("link", { name: "Perangkat" }).click();

  // Editing from the row menu keeps the customer and saves nothing on Batal.
  await page.getByRole("button", { name: "Menu mikrotik-edge-01", exact: true }).click();
  await page.getByRole("menuitem", { name: "Ubah perangkat" }).click();
  await page.getByRole("dialog").getByLabel("Alamat IP").waitFor();
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(300);
    await page.screenshot({ path: join(out, `edit-device-${width}x${height}.png`) });
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("dialog").getByRole("button", { name: "Batal" }).click();

  await page.getByRole("link", { name: "mikrotik-edge-01" }).click();
  await page.getByRole("heading", { name: "mikrotik-edge-01" }).waitFor();
  // The overview of a device: the sensor strip, the faceplate with its legend,
  // and the traffic of the busiest port.
  await page.locator(".sstrip .stile", { hasText: "Port aktif" }).waitFor();
  for (const label of ["CPU", "Memori", "Suhu", "Latensi", "Packet loss"]) await page.locator(".sstrip .strip-label", { hasText: label }).waitFor();
  await page.locator(".face-legend", { hasText: "Admin down" }).waitFor();
  await page.locator(".chart-legend", { hasText: "Keluar" }).waitFor();
  // A port is a button: focusing it from the keyboard shows its figures.
  const jack = page.locator(".face").getByRole("button", { name: /^ether1, / });
  await jack.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await page.getByRole("tooltip").getByText("Error 24 jam").waitFor();
  await page.getByRole("tooltip").getByText("Discard 24 jam").waitFor();
  await page.keyboard.press("Enter");
  await page.getByRole("heading", { name: "Trafik ether1" }).waitFor();
  if ((await jack.getAttribute("aria-pressed")) !== "true") throw new Error("the picked port is not marked as pressed");
  await page.keyboard.press("Escape");
  await page.mouse.move(0, 0);
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(800);
    await page.screenshot({ path: join(out, `device-${width}x${height}.png`) });
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  // A tile opens the graph of its metric.
  await page.locator(".sstrip .stile", { hasText: "CPU" }).click();
  await page.locator(".graphs .metric.on", { hasText: "CPU" }).waitFor();
  await page.locator(".chart").first().waitFor();
  // A pack poller shows on a device only once it stored data, and a new
  // device's first run lands at a random point within the poller's
  // interval (60 s for Lease DHCP, 120 s for Optik SFP).
  const waitUntil = Date.now() + 150_000;
  while (!(await page.locator(".metrics", { hasText: "Lease DHCP" }).count())) {
    if (Date.now() > waitUntil) throw new Error("the device graphs never showed Lease DHCP");
    await page.waitForTimeout(5000);
    await page.reload();
    await page.getByRole("heading", { name: "mikrotik-edge-01" }).waitFor();
    await page.locator(".chart").first().waitFor();
  }
  await page.waitForTimeout(1500);
  await shot("04-device-graphs");

  await waitForTables("mikrotik-edge-01", ["sfp-sfpplus1", "sfp-sfpplus2"]);
  await shot("04b-device-tables");

  await page.getByRole("tab", { name: /Port/ }).click();
  await page.locator(".ports table tbody tr").first().waitFor();
  await page.locator(".ports .linkish").first().click();
  await page.locator(".port-chart .chart").first().waitFor();
  await page.waitForTimeout(1500);
  await shot("05-device-ports");

  // Real-time traffic of the same port: two readings give a rate. The
  // simulator counts 4 000 000 bytes a second into sfp-sfpplus1 (32 Mbps).
  await page.locator(".port-chart").getByRole("button", { name: "Real-time" }).click();
  await page.waitForFunction(() => /Mbps$/.test(document.querySelector(".chart-live .chart-legend strong")?.textContent ?? ""), null, { timeout: 15_000 });
  const liveIn = parseFloat(await page.locator(".chart-live .chart-legend strong").first().innerText());
  if (!(liveIn > 28 && liveIn < 36)) throw new Error(`real-time traffic in: ${liveIn} Mbps, want about 32`);
  await page.waitForTimeout(4000);
  await shot("05b-device-live");
  await page.locator(".port-chart").getByRole("button", { name: "Real-time" }).click();
  await page.locator(".port-chart .chart-live").waitFor({ state: "detached" });

  for (const [host, texts, name] of [
    ["ruijie-dist-01", ["TenGigabitEthernet 0/25", "TenGigabitEthernet 0/26"], "04c-ruijie-tables"],
    ["aruba-ap-lobby", ["AP-Lobby-1", "AP-Lobby-2"], "04d-aruba-tables"],
  ]) {
    await page.getByRole("navigation", { name: "Menu" }).getByRole("link", { name: "Perangkat", exact: true }).click();
    await page.getByRole("heading", { name: "Perangkat", level: 1 }).waitFor();
    await page.getByRole("link", { name: host }).click();
    await page.getByRole("heading", { name: host }).waitFor();
    await waitForTables(host, texts);
    await shot(name);
  }

  await page.getByRole("link", { name: /^Alert( \d+)?$/ }).click();
  await page.getByRole("heading", { name: "Alert", level: 1 }).waitFor();
  // Three tabs, each with its count.
  for (const name of ["Aktif", "Diakui", "Selesai"]) await page.getByRole("tab", { name: new RegExp(`^${name}\\s*\\d+$`) }).waitFor();
  await page.locator(".act").first().waitFor();
  await page.waitForTimeout(500);
  await shot("06-alerts");
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(300);
    for (const [name, file] of [["Aktif", "active"], ["Diakui", "acked"], ["Selesai", "resolved"]]) {
      await page.getByRole("tab", { name: new RegExp(`^${name}`) }).click();
      await page.screenshot({ path: join(out, `alerts-${file}-${width}x${height}.png`) });
    }
    await page.getByRole("tab", { name: /^Aktif/ }).click();
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  // A search with no match says so and can be cleared.
  const find = page.getByRole("searchbox", { name: "Cari judul, perangkat, atau pelanggan" });
  await find.fill("tidak-ada-yang-begini");
  await page.getByText("Tidak ada alert di tab ini yang cocok").waitFor();
  await page.getByRole("button", { name: "Hapus pencarian" }).click();
  await page.locator(".act").first().waitFor();

  await page.getByRole("link", { name: "Poller SNMP" }).click();
  await page.getByRole("heading", { name: "Poller SNMP" }).waitFor();
  await page.locator(".table-wrap table tbody tr").first().waitFor();
  const pollers = await page.locator(".table-wrap table tbody").innerText();
  // Compare whole cells: "Optik SFP" is a substring of "Optik SFP Ruijie".
  const absent = ["Lease DHCP", "Optik SFP", "Optik SFP Ruijie", "AP Aruba Instant"].filter((n) => !pollers.split(/[\t\n]/).some((cell) => cell.trim() === n));
  if (absent.length) throw new Error(`poller list is missing ${absent.join(", ")}`);
  await shot("06b-pollers");

  // The seed switched on the ready-made rule for the weak SFP of the demo tenant.
  const pickCustomer = async (name) => {
    await page.getByRole("button", { name: /^Pelanggan: / }).click();
    await page.getByRole("option", { name, exact: true }).click();
  };
  await pickCustomer("PT Demo Nusantara");
  await page.getByRole("link", { name: "Aturan alert" }).click();
  await page.getByRole("heading", { name: "Aturan alert", level: 1 }).waitFor();
  const ready = page.locator(".ru-templates");
  await ready.getByRole("heading", { name: "Aturan siap pakai" }).waitFor();
  const weak = ready.getByRole("checkbox", { name: "Aktif Sinyal SFP lemah", exact: true });
  await weak.waitFor({ timeout: 15000 });
  if (!(await weak.isChecked())) throw new Error("the ready-made rule Sinyal SFP lemah is not switched on");
  await page.waitForTimeout(300);
  await shot("06c-rules");
  await pickCustomer("Semua pelanggan");

  // The seed gave the simulated MikroTik the fake router's API credential.
  await page.getByRole("link", { name: "Kredensial", exact: true }).click();
  await page.getByRole("heading", { name: "Kredensial", level: 1 }).waitFor();
  await rowWith("Router tiruan").getByRole("cell", { name: /^RouterOS API/ }).waitFor();

  await page.getByRole("navigation", { name: "Menu" }).getByRole("link", { name: "Perangkat", exact: true }).click();
  await page.getByRole("heading", { name: "Perangkat", level: 1 }).waitFor();
  await page.getByRole("link", { name: "mikrotik-edge-01", exact: true }).click();
  await page.getByRole("heading", { name: "mikrotik-edge-01" }).waitFor();
  const device = new URL(page.url());
  device.searchParams.set("tab", "clients");
  await page.goto(device.href);
  await waitReloading(rowWith("laptop-keuangan"), "laptop-keuangan in the Klien tab");
  const chips = page.getByRole("group", { name: "Sumber", exact: true });
  await waitReloading(chips.getByRole("button", { name: /^DHCP\s*\d+$/ }), "the DHCP chip");
  // The pool block above the table: the demo guest pool is 90.9% used.
  const pools = page.getByRole("region", { name: "Pool DHCP", exact: true });
  await waitReloading(pools.getByText("pool-tamu", { exact: true }), "pool-tamu in the Pool DHCP block");
  await pools.getByText("10 dari 11 alamat", { exact: true }).waitFor();
  // Hotspot clients come from an SNMP poller with a 300 s interval, so on a
  // fresh database its first run can be more than 5 minutes away.
  await waitReloading(chips.getByRole("button", { name: /^Hotspot\s*\d+$/ }), "the Hotspot chip", 360_000);
  await shot("clients-tab");

  // The first connection to the router pinned its certificate.
  await page.getByRole("button", { name: "Ubah perangkat", exact: true }).click();
  await page.getByRole("dialog").getByText(/^Sertifikat dipin:/).waitFor();

  // Reload first: the edit dialog is modal and covers the menu.
  await page.goto(base);
  await page.getByRole("link", { name: "Cari klien", exact: true }).click();
  await page.getByRole("heading", { name: "Cari klien", level: 1 }).waitFor();
  await page.getByRole("searchbox", { name: "Cari MAC, IP, atau nama", exact: true }).fill("3c22fb");
  await page.getByRole("button", { name: "Cari", exact: true }).click();
  await rowWith("laptop-keuangan").getByRole("link", { name: "mikrotik-edge-01", exact: true }).waitFor();
  await shot("client-search");

  await page.getByRole("link", { name: /^Alert( \d+)?$/ }).click();
  await page.getByRole("heading", { name: "Alert", level: 1 }).waitFor();
  await waitReloading(page.locator(".act", { hasText: /Pool DHCP pool-tamu penuh/ }), "the open alert of the full DHCP pool");

  // Ctrl K reaches the global search from any page; Enter opens a result.
  await page.keyboard.press("Control+k");
  await page.keyboard.type("mikrotik-edge");
  const found = page.getByRole("option", { name: /mikrotik-edge-01/ }).first();
  await found.waitFor();
  // The status is written out, not only shown by the dot's colour.
  if (!/\bUp\b/.test(await found.innerText())) throw new Error("the device search result has no status word");
  await shot("09-global-search");
  await page.keyboard.press("Enter");
  await page.getByRole("heading", { name: "mikrotik-edge-01", level: 1 }).waitFor();
  // A client result opens the client search already filled in and run.
  await page.keyboard.press("/");
  await page.keyboard.type("laptop-keuangan");
  await page.getByRole("option", { name: /laptop-keuangan/ }).first().click();
  await rowWith("laptop-keuangan").first().waitFor();

  await page.getByRole("button", { name: /^Alert terbaru/ }).click();
  await page.getByRole("dialog", { name: "Alert terbaru" }).getByRole("link", { name: /Pool DHCP pool-tamu penuh/ }).waitFor();
  await shot("10-bell");
  await page.keyboard.press("Escape");

  // The core switch is cabled to three monitored devices. Ruijie answers over
  // LLDP and CDP and is still one entry.
  const core = (await (await ctx.request.get(`${base}/api/v1/devices`)).json()).find((d) => d.hostname === "cisco-core-01");
  await page.goto(`${base}/devices/${core.id}?tab=neighbors`);
  const neighbours = page.locator(".table tbody tr");
  await waitReloading(neighbours.filter({ hasText: "ruijie-dist-01" }).filter({ hasText: "CDP" }), "ruijie-dist-01 over CDP in the Tetangga tab", 60_000);
  for (const host of ["mikrotik-edge-01", "ruijie-dist-01", "fortigate-hq-01"]) {
    await waitReloading(neighbours.getByRole("link", { name: host, exact: true }), `${host} in the Tetangga tab`, 60_000);
  }
  const entries = await neighbours.allInnerTexts();
  if (entries.length !== 3 || entries.some((r) => r.includes("Belum dipantau"))) {
    throw new Error(`cisco-core-01 should have 3 matched neighbours:\n${entries.join("\n")}`);
  }
  const ruijie = entries.find((r) => r.includes("ruijie-dist-01"));
  if (!ruijie.includes("LLDP") || !ruijie.includes("CDP")) throw new Error(`ruijie-dist-01 is not one LLDP and CDP entry: ${ruijie}`);
  await shot("10b-neighbors");

  await page.getByRole("link", { name: "Peta jaringan", exact: true }).click();
  await page.getByRole("heading", { name: "Peta jaringan", level: 1 }).waitFor();
  for (const host of SIMULATED) await page.locator(".map-node", { hasText: host }).waitFor();
  await page.waitForTimeout(500);
  await shot("11-map");

  // The NOC wall screen: the summary rotates, ?layar=2 pins the map and
  // ?layar=3 the availability (checked with the pages below).
  await page.goto(`${base}/noc`);
  await page.getByRole("heading", { name: "GNC NOC" }).waitFor();
  await page.getByText("Layar 1 dari 3").waitFor();
  await page.locator(".noc-tile", { hasText: "PT Demo Nusantara" }).waitFor();
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(800);
    await page.screenshot({ path: join(out, `noc-1-${width}x${height}.png`) });
  }
  await page.keyboard.press("ArrowRight");
  await page.getByText("Layar 2 dari 3").waitFor();
  await page.keyboard.press("ArrowLeft");
  await page.getByText("Layar 1 dari 3").waitFor();
  await page.goto(`${base}/noc?layar=2`);
  await page.getByText("Layar 2 dari 3").waitFor();
  await page.locator(".noc-map .map-node", { hasText: "cisco-core-01" }).waitFor();
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(800);
    await page.screenshot({ path: join(out, `noc-2-${width}x${height}.png`) });
  }
  await page.setViewportSize({ width: 1440, height: 900 });

  // Every page of the app at the two sizes the design is checked at.
  const inventory = await (await ctx.request.get(`${base}/api/v1/devices`)).json();
  const cisco = inventory.find((d) => d.hostname === "cisco-core-01");
  if (!cisco) throw new Error("the API lists no cisco-core-01");
  const customers = await (await ctx.request.get(`${base}/api/v1/tenants`)).json();
  const [demo, other] = ["demo", "contoh"].map((slug) => customers.find((c) => c.slug === slug));
  if (!demo || !other) throw new Error("the demo customers are missing; run the dev seed");
  const title = (name) => page.getByRole("heading", { name, level: 1 });
  const PAGES = [
    ["ringkasan", "/", () => page.locator(".map-node", { hasText: "cisco-core-01" })],
    ["devices", "/devices", () => page.locator(".dtable tbody tr")],
    ["devices-new", "/devices/new", () => title("Tambah perangkat")],
    ["device-cisco", `/devices/${cisco.id}`, () => page.locator(".chart")],
    ["map", "/map", () => page.locator(".map-node", { hasText: "cisco-core-01" })],
    ["alerts", "/alerts", () => page.locator(".act")],
    ["clients", "/clients", () => title("Cari klien")],
    ["rules", "/rules", () => title("Aturan alert")],
    ["channels", "/channels", () => title("Kanal notifikasi")],
    ["credentials", "/credentials", () => page.getByRole("cell", { name: "Router tiruan", exact: true })],
    ["tenants", "/tenants", () => page.getByRole("cell", { name: "CV Contoh Jaya", exact: true })],
    ["pollers", "/pollers", () => page.locator(".table-wrap table tbody tr")],
    ["users", "/users", () => page.getByRole("cell", { name: "viewer@contoh.local", exact: true })],
    ["profile", "/profile", () => title("Profil")],
    ["noc", "/noc", () => page.locator(".noc-tile")],
    ["reports", "/reports", () => page.locator(".report-row", { hasText: "PT Demo Nusantara" }).locator(".daybar-ok")],
    ["report-demo", `/reports?tab=availability&tenant=${demo.id}`, () => page.locator(".report-bars", { has: page.locator(".daybar-ok") })],
    ["capacity", "/reports?tab=capacity", () => page.locator(".fc-table tbody tr")],
    ["noc-3", "/noc?layar=3", () => page.locator(".noc-sla li", { hasText: "PT Demo Nusantara" }).locator(".daybar-ok")],
  ];
  // The live readings are flat, so on an older demo history the port and memory
  // trends break and their forecasts drop out; the pool's lasts for weeks.
  const age = await demoHistoryAge();
  const forecasts = ["Pool DHCP pool-tamu"];
  if (age < 12) forecasts.push("Port sfp-sfpplus1", "Memori cisco-core-01");
  else console.log(`demo history is ${Math.floor(age)} h old; port and memory forecasts may have aged out — delete .dev/vm for a fresh demo`);
  for (const [width, height] of [[1920, 1080], [1366, 768]]) {
    await page.setViewportSize({ width, height });
    for (const [name, path, ready] of PAGES) {
      await page.goto(base + path);
      await ready().first().waitFor();
      await page.waitForTimeout(1500);
      await page.screenshot({ path: join(out, `page-${name}-${width}x${height}.png`), fullPage: true });
      if (name === "report-demo") {
        const report = await page.locator(".report").innerText();
        const absent = SIMULATED.filter((h) => !report.includes(h));
        if (absent.length) throw new Error(`the report of PT Demo Nusantara is missing ${absent.join(", ")}`);
      }
      if (name === "capacity") {
        const rows = await page.locator(".fc-table tbody tr").allInnerTexts();
        const absent = forecasts.filter((item) => !rows.some((r) => r.includes(item)));
        if (absent.length) throw new Error(`the capacity table is missing ${absent.join(", ")}`);
      }
      // The compact map is fitted small; its labels must not shrink with it.
      if (name === "ringkasan" && width === 1366) {
        for (const label of [".map-name", ".map-site text"]) {
          const heights = await page.locator(`.map ${label}`).evaluateAll((els) => els.map((el) => el.getBoundingClientRect().height));
          if (!heights.length || Math.min(...heights) < 11) throw new Error(`${label} renders ${Math.min(...heights).toFixed(1)}px tall at 1366x768`);
        }
        // Site names keep to their box (boxes and names are drawn in the same order).
        const spill = await page.locator(".map").evaluate((map) => {
          const boxes = [...map.querySelectorAll(".map-site rect")];
          return [...map.querySelectorAll(".map-site text")]
            .filter((el, i) => el.getBoundingClientRect().right > boxes[i].getBoundingClientRect().right + 2)
            .map((el) => el.textContent);
        });
        if (spill.length) throw new Error(`site names spill out of their boxes: ${spill.join("; ")}`);
      }
    }
    // The map coloured by use: the four cables of the demo are on it, the
    // unmonitored neighbour is hidden.
    await page.goto(`${base}/map`);
    const util = page.getByRole("button", { name: "Utilisasi", exact: true });
    await waitReloading(util, "the Utilisasi mode of the map");
    await util.click();
    await page.locator('.map-edge[data-edge^="n:"]').first().waitFor();
    const cables = await page.locator('.map-edge[data-edge^="n:"]').count();
    if (cables !== 4) throw new Error(`the map draws ${cables} physical links, want 4`);
    await page.waitForTimeout(800);
    await page.screenshot({ path: join(out, `page-map-util-${width}x${height}.png`), fullPage: true });
  }
  await page.setViewportSize({ width: 1440, height: 900 });

  // A customer viewer sees poller results but no poller admin or SNMP walk.
  const viewer = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, locale: "id-ID" });
  const vp = await viewer.newPage();
  vp.on("console", (m) => m.type() === "error" && !expected(m) && errors.push(`console(viewer): ${m.text()} (${m.location().url})`));
  vp.on("pageerror", (e) => errors.push(`pageerror(viewer): ${e.message}`));
  await vp.goto(base);
  await vp.getByLabel("E-mail").fill(process.env.GNC_VIEWER_EMAIL ?? "viewer@demo.local");
  await vp.getByLabel("Kata sandi").fill(process.env.GNC_VIEWER_PASSWORD ?? "gnc-viewer-123");
  await vp.getByRole("button", { name: "Masuk" }).click();
  await vp.getByRole("heading", { name: "Ringkasan jaringan" }).waitFor();
  await vp.getByRole("region", { name: "Peta jaringan", exact: true }).locator(".map-node", { hasText: "cisco-core-01" }).waitFor();
  if ((await vp.locator("main").innerText()).includes("router-cabang-bogor")) throw new Error("the viewer's overview shows another customer's device");
  await vp.screenshot({ path: join(out, "14-viewer-dashboard.png"), fullPage: true });
  // A viewer reads their own customer's availability; another one does not exist.
  for (const [id, want] of [[demo.id, 200], [other.id, 404]]) {
    const got = (await viewer.request.get(`${base}/api/v1/availability/${id}`)).status();
    if (got !== want) throw new Error(`the viewer got ${got} for the availability of customer ${id}, want ${want}`);
  }
  if (await vp.getByRole("link", { name: "Poller SNMP" }).count()) throw new Error("a tenant viewer sees Poller SNMP in the menu");
  await vp.getByRole("navigation", { name: "Menu" }).getByRole("link", { name: "Perangkat", exact: true }).click();
  await vp.getByRole("heading", { name: "Perangkat", level: 1 }).waitFor();
  await vp.locator(".dtable tbody tr").first().waitFor();
  await vp.getByRole("link", { name: "mikrotik-edge-01" }).click();
  await vp.getByRole("heading", { name: "mikrotik-edge-01" }).waitFor();
  await vp.locator(".face .jack").first().waitFor();
  await vp.locator(".sstrip .stile").first().waitFor();
  await vp.locator(".chart").first().waitFor();
  if (await vp.getByRole("button", { name: "SNMP walk" }).count()) throw new Error("a tenant viewer sees the SNMP walk button");
  await vp.screenshot({ path: join(out, "08-viewer-device.png"), fullPage: true });

  // The viewer's map draws their own devices and nobody else's.
  await vp.getByRole("link", { name: "Peta jaringan", exact: true }).click();
  await vp.locator(".map-node", { hasText: "cisco-core-01" }).waitFor();
  if ((await vp.locator(".map-canvas").innerText()).includes("router-cabang-bogor")) throw new Error("the viewer's map shows another customer's device");
  await vp.screenshot({ path: join(out, "12-viewer-map.png"), fullPage: true });

  // CV Contoh Jaya's router hangs under cisco-core-01 of another customer: its
  // viewer sees only "Jaringan GNC" in that place, on the map and on the wall.
  // The parent and the viewer come from the dev seed.
  const branch = inventory.find((d) => d.hostname === "router-cabang-bogor");
  if (branch?.parent_id !== cisco.id || cisco.tenant_id === branch.tenant_id) {
    throw new Error("router-cabang-bogor does not hang under cisco-core-01 of another customer; run the dev seed");
  }
  const contoh = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, locale: "id-ID" });
  const op = await contoh.newPage();
  op.on("console", (m) => m.type() === "error" && !expected(m) && errors.push(`console(contoh): ${m.text()} (${m.location().url})`));
  op.on("pageerror", (e) => errors.push(`pageerror(contoh): ${e.message}`));
  await op.goto(base);
  await op.getByLabel("E-mail").fill(process.env.GNC_CONTOH_VIEWER_EMAIL ?? "viewer@contoh.local");
  await op.getByLabel("Kata sandi").fill(process.env.GNC_CONTOH_VIEWER_PASSWORD ?? "gnc-viewer-123");
  await op.getByRole("button", { name: "Masuk" }).click();
  await op.getByRole("heading", { name: "Ringkasan jaringan" }).waitFor();
  for (const [path, ready, file] of [
    ["/map", ".map-node", "13-viewer-map-external"],
    ["/noc?layar=1", ".noc-tile", "13b-viewer-noc-summary"],
    ["/noc?layar=2", ".noc-map .map-node", "13c-viewer-noc-map"],
  ]) {
    await op.goto(base + path);
    await op.locator(ready).first().waitFor();
    if (path !== "/noc?layar=1") await op.locator(".map-node", { hasText: "Jaringan GNC" }).waitFor();
    await op.waitForTimeout(800);
    // The whole document, so that hidden text and labels count too.
    if ((await op.content()).includes(cisco.hostname)) throw new Error(`${path} names ${cisco.hostname} to a customer who may not see it`);
    await op.screenshot({ path: join(out, `${file}.png`), fullPage: true });
  }

  const phone = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1, storageState: await ctx.storageState() });
  const mp = await phone.newPage();
  mp.on("console", (m) => m.type() === "error" && errors.push(`console(mobile): ${m.text()}`));
  await mp.goto(base);
  await mp.locator(".strip").waitFor();
  await mp.locator(".map-node").first().waitFor();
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
