# Tahap 2a — keputusan eksekusi dan sisa pekerjaan

Catatan ini menyimpan semua keputusan (ruling) yang diambil selama eksekusi rencana
`docs/superpowers/plans/2026-12-23-tahap2a-tampilan-baru.md`, dan semua temuan kecil yang
sengaja ditunda. Baris di bawah disalin apa adanya dari buku catatan eksekusi (bahasa Inggris).
Setiap keputusan menyebut alasannya dan biayanya bila keliru, supaya mudah dibatalkan.

Rentang commit: `4e617dd..1625ffa` di cabang `tahap2-tampilan-advance`.
Tinjauan akhir seluruh cabang: siap digabung setelah perbaikan; perbaikan sudah masuk
(`7e9bed7`, `ec3224a`, `989ad77`, `1625ffa`) dan tinjauan ulang menyatakan semua temuan selesai.

## Keputusan yang diambil (urut waktu)

- Ruling: Each UI task (T6–T13) updates the assertions in `scripts/ui-smoke.mjs` that its own UI change breaks, so the smoke stays green between tasks; T14 extends it — why: T6 Step 4 runs the smoke against a UI that no longer has `.rack .port` — cost if wrong: small smoke-script churn per task.
- Ruling: Map latency uses `devices.icmp_rtt_ms` (already stored per poll) for `Node.RTTms`; no VictoriaMetrics query in the topology handler — why: plan leaves the source open, the column exists — cost if wrong: latency ring lags by one poll.
- Task 1: Ruling: accept cookie renewal in auth.Require beyond the brief — spec §9.5 wants a NOC TV never logged out while in use; without renewing the cookie Max-Age the browser drops it after 7 days regardless of DB expiry — cost if wrong: one extra Set-Cookie per hour per session.
- Task 1: Ruling: accept non-transactional parent-cycle check — two concurrent saves forming a loop is a narrow race on staff-only edits and the status code tolerates loops (query terminates) — cost if wrong: a loop could exist until next edit.
- Ruling: from Task 3 on, implementers follow their own harness's commit attribution line (the model that wrote the code); Tasks 1-2 keep the Opus trailer already committed — why: each agent's harness sets attribution for commits it creates and no user instruction overrides it; forcing one name misattributes — cost if wrong: mixed trailers across commits, no history rewrite needed.
- Task 2: Ruling: ack response not enriched with held_devices (list only) — UI refetches the list after Akui — cost if wrong: a client reading the ack body sees null.
- Task 3: Ruling: global search audits with the existing action name "clients.search" (plan test text says client.search) — the plan says 'audited exactly like GET /clients', which uses clients.search — cost if wrong: audit filter on a renamed action.
- Task 2: Ruling: plan-mandated finding (port-filtered if_util_high rule sets the device-wide threshold) — rules with a non-empty port filter (Params.Ports) are skipped when computing the device-wide if_util_high in alerting.Thresholds — spec §9.3 draws the line only where a rule applies; a rule limited to port 1 does not apply to port 2's chart, and the response is one number per kind — cost if wrong: a port-only rule draws no line on its own port's chart.
- Task 3: Ruling: accept memory sparkline taking the highest series per timestamp, audit only when results include clients (plan text), no tenant label in the sparkline query (ids prefiltered by scope) — all match the plan's stated behaviour — cost if wrong: memory sparkline shows the fullest pool.
- Task 4: Ruling: accept that edges to ext:gnc all show down when any hidden parent is down — the brief fixes one ext:gnc node whose status is down if any hidden parent is down, and edge status follows the drawn nodes; splitting would reveal how many hidden parents exist — cost if wrong: a child of a healthy hidden parent shows a red link.
- Task 4: Ruling: accept GET /topology returning only layout positions for keys in the returned graph, and a partial-scope noc PUT "all" keeping positions it cannot see — prevents leaking or erasing other tenants' positions — cost if wrong: none visible to users.
- Task 5: Ruling: plan arithmetic slip (3x80+60 = 300, not > 300) — fitTabs keeps tabs + "Lainnya" strictly below the available width when overflowing, so the plan's pinned test value {visible:2} holds — cost if wrong: one tab fewer shown at an exact-fit width.
- Task 6: Ruling: global search covers the caller's whole scope, not the customer selected in the top bar; opening a client result shows Cari klien for all customers — search is a "find anything I may see" tool (spec §7) — cost if wrong: staff see results from other customers than the one selected.
- Task 7: Ruling: the cross-tenant "Jaringan GNC" check uses a CV Contoh Jaya viewer (viewer@contoh.local), not viewer@demo.local — the plan's Task 7 text named the wrong viewer (the Demo tenant owns the parent); Task 14 already says to add a CV viewer — cost if wrong: none.
- Task 8: Ruling: accept renaming the acknowledge action from "Tangani/Ditangani" to "Akui/Diakui" on Ringkasan, the Alert page and the bell — spec §8/§9.4 call the action "Akui" and use "Tangani" for opening the device — cost if wrong: a wording change users notice.
- Task 8: Ruling: accept that busiest_ports is typed but not drawn on Ringkasan — spec §8 lists no busiest-links panel; the data stays available for the NOC screens — cost if wrong: one unused API field until Task 13.
- Task 8: Ruling: flapping and never-polled devices fall in none of the five strip segments — spec §8 fixes the segments — cost if wrong: the strip total can be below the device count.
- Task 9: Ruling: editing stays a dialog (opened from the device page and the list's row menu) using the same DeviceForm sections — the brief lists no edit route and the existing app edits in a dialog — cost if wrong: a cramped edit form on small screens.
- Task 9: Ruling: device rows keep the server's stable order (DESIGN.md) rather than problem rows first — spec §8 asks only for a status background on problem rows — cost if wrong: problems are not at the top of a long page.
- Task 10: Ruling: discards are polled (poller.InDiscards/OutDiscards) but never written to VictoriaMetrics, so the faceplate tooltip cannot show them; spec §9.1 asks for errors and discards — add a discards metric and a "discards" graph kind in this task's fix round (small backend change) — cost if wrong: one extra metric series per port.
- Task 10: Ruling: an "Informasi perangkat" panel holds the mockup's Tetangga slot until 2d — no fake neighbour data in 2a — cost if wrong: none.
- Task 10: Ruling: a long-open device alert tints the whole chart window (spec §9.3 bands) — cost if wrong: charts look alarming while a device alert stays open.
- Task 10: Ruling: traffic chart y range includes the threshold only when the data's max reaches at least 25% of it; otherwise the axis scales to the data and the legend says "Ambang alert 90% di atas skala grafik" — spec §9.3 requires the line but not the scaling, and an idle port flattened to zero is unreadable — cost if wrong: a threshold far above traffic is not drawn on the plot, only named in the legend.
- Task 12: Ruling: the noLegacy test bans old patch-panel class tokens taken from the main-branch styles.css (git show main:web/src/styles.css) minus any class defined under web/src/styles/ — so Task 10's new faceplate classes .jack/.jack-bar (faceplate.css) stay allowed even though the brief names 'jack'; match whole class tokens, not substrings — the brief's own derivation rule ('selectors that no longer exist in web/src/styles/') settles the conflict — cost if wrong: one old 'jack' usage could survive unflagged.
- Task 11: Ruling: /alerts fetches state=open&limit=1000 (firing + acknowledged, the API's max) and state=resolved&limit=500, merged by id, instead of the brief's single state=all&limit=500 — newest-first truncation would drop an old still-firing alert from Aktif while the Ringkasan still shows it — cost if wrong: two requests per load.
- Task 11: Ruling: tab counts follow the search text; resolved rows link "Buka perangkat"; the alert details line is kept as secondary text on the Alert page only (Ringkasan stays compact) — the old page showed details and losing them hides the measured value — cost if wrong: taller rows on /alerts.
- Task 13: Ruling: NOC alerts ordered unacknowledged first, then severity, then oldest (the mockup's rows), not strictly "terlama di atas" — an unacknowledged alert is what the wall must surface — cost if wrong: an old acknowledged alert sits below newer unacknowledged ones.
- Task 13: Ruling: alerts and customer tiles that do not fit are hidden behind an "N lagi tidak muat" count rather than paged — a wall screen has no scroll and rotation already cycles screens — cost if wrong: at 1366x768 only ~3 alerts and ~12 tiles show.
- Task 13: Ruling (revises the earlier ordering ruling): on the wall, alerts order by severity first (critical above warning above info), then unacknowledged before acknowledged, then newest first within a group, and the panel caption says so — with clipping, the old order hid the only Down alert at 1366x768 and pushed new alerts (and their one flash, spec §9.5) off screen; spec beats the mockup's "terlama di atas" caption — cost if wrong: an old unacknowledged warning can sit below a newer acknowledged critical.
- Task 13: Ruling: the caption "terparah dan terbaru di atas" / "most severe and newest first" satisfies the revised ordering ruling — it is the controller's own example wording from the dispatch, and the unacknowledged-first step is visible through each row's "Diakui" mark — cost if wrong: the caption omits one sort key.
- Final: Ruling: alert rows follow the mockup — line 1 the device name with the severity pill, line 2 a sentence-case description built from the alert's kind and target (API adds `kind` from rules.kind via LEFT JOIN, `device_down` for rule-less device alerts, and `target`, the title's part after " — ", split by a Go helper sharing the separator with the title builder), line 3 customer, location and since; notification titles stay unchanged for channels — the mockup and DESIGN.md's no-all-caps rule bind, and the notification text must not change for existing channels — cost if wrong: one API field pair and i18n templates per kind.
- Final: Ruling: compact-map text is counter-scaled so labels render at a constant ≥11 px screen size whatever the fit scale; node rings still scale — cost if wrong: labels can overlap on dense compact maps.
- Final: Ruling: fix wave also takes M1 HeldBehind skips disabled devices, M2 session renewal in one query, M3 useLive predicate before the debounce, M4 NOC timer in days past 24 h, M5 units on strip and busiest links, M6 staff see the parent named/staff wording on the map panel, M7 fonts.ready registered once, M9 masking asserts on reset-pin and poll, plus Akui disabled in flight and reload on failure, strip not showing "0 sudah diakui" when alerts fail, Port aktif note nowrap, tile sparklines on a fixed 24 h window with isolated samples drawn as dots — all cheap and touching screens the owner will rate — cost if wrong: a larger single fix wave.
- Final: Ruling: M10 (clients.search audit row per debounced type-ahead with client hits) stays — the audit is a deliberate privacy trail for client lookups and noise is preferable to a gap — cost if wrong: more audit rows.
- Final: Ruling: M8 — correcting the Task 10 discards cost note: the poller writes two series per interface (in and out), virtual interfaces included, so VictoriaMetrics cardinality grows by 2 per ifIndex, not 1 per port.

## Belum diverifikasi secara visual

- Task 9: ⚠️ latency sparklines look sparse on the dev stack (gaps from restarts) — recheck in Task 14 with continuous polling.
- Task 11: ⚠️ root-cause box on /alerts not seen with real held devices — recheck in Task 14 visual check once parent links are seeded.
- Task 14: ⚠️ device-detail sensor-strip sparklines are dots/slivers on the dev stack (data gaps from restarts) — carried to final review.
- Final: root-cause box ("Akar masalah: N perangkat …") checked by API tests and once by hand during Task 14; regenerate the screenshots with a down parent before the owner demo.

## Temuan kecil yang ditunda

- Task 1: minor (deferred): cycle check and write not in one transaction (advisory lock would close the race) — see ruling above.
- Task 1: minor (deferred): auth/session.go Lookup discards a failed renewal UPDATE without logging.
- Task 1: minor (deferred): api_test does not assert parent masking on reset-pin and poll responses.
- Task 2: minor (deferred): HeldBehind lists disabled devices still marked unreachable (add AND NOT d.disabled).
- Task 2: minor (deferred): ack response returns held_devices null while the list returns [] (UI refetches list).
- Task 2: minor (deferred): nested outages list a device under both roots (UI must not sum counts).
- Task 2: minor (deferred): untested branches — resolved device_down gets no held list; deleted-rule device_down; HeldBehind on a stored cycle; tag-scoped rule via the endpoint.
- Task 2: minor (deferred): port-filtered if_util_high rules draw no threshold line on any chart (one number per kind by ruling).
- Task 3: minor (deferred): search client scoping not tested across tenants (add tenant B client).
- Task 3: minor (deferred): tenant search not tested for a NOC with assigned tenants.
- Task 3: minor (deferred): memory sparkline shows the fullest pool (max by device would be simpler).
- Task 3: minor (deferred): type-ahead writes one clients.search audit row per request with client hits — T6 GlobalSearch debounces at 200 ms per plan.
- Task 3: minor (deferred): sparklines loads all scoped device rows to filter ids.
- Task 4: minor (deferred): edge status treats a visible unreachable end as up (switch->AP behind a down core reads up), while a hidden unreachable parent counts as down.
- Task 4: minor (deferred): one failed hidden parent turns every ext:gnc edge down (product call; ruled above).
- Task 4: minor (deferred): partial-noc "all" layout save is an unlocked read-merge-write; merged row can exceed 2000 positions.
- Task 4: minor (deferred): layout-key parsing repeated in canEditLayout, validLayoutKey and audit tenant id.
- Task 4: minor (deferred): out-of-scope parents loaded one query each in buildTopology.
- Task 4: minor (deferred): no test for noc-with-one-tenant layout_key or the topology.layout_save audit entry.
- Task 5: minor (deferred): selected tab underline may be clipped by .tabs overflow:hidden with -1px margin.
- Task 5: minor (deferred): new CSS overrides only; base rules for .tabs/.tab/.seg/.led/.field/.sev and the flapping reduced-motion dot still live in styles.css — Task 12 must move them, not just delete the file.
- Task 5: minor (deferred): hover-opened Tooltip cannot be dismissed with Esc (WCAG 1.4.13).
- Task 5: minor (deferred): Modal close button may pop its tooltip when a dialog opens by keyboard.
- Task 5: minor (deferred): Select type-ahead does not cycle on a repeated letter.
- Task 5: minor (deferred): when the selected tab overflows into the menu, no visible role=tab is aria-selected.
- Task 5: minor (deferred): no committed DOM test for Select, Menu or Tabs behaviour.
- Task 5: minor (deferred): when no tab fits, the empty tab list still adds a 4px gap before More (very narrow bars only).
- Task 5: minor (deferred): More is always as wide as the longest tab label (cost of the loop fix); tabs loop and popup scroll fixes have no committed regression test.
- Task 6: minor (deferred): badge counts use font-size 10px, outside the type scale.
- Task 6: minor (deferred): phone menu button and small-width avatar button have aria-label but no tooltip.
- Task 6: minor (deferred): current language marked only by an aria-hidden icon (use menuitemradio + aria-checked).
- Task 6: minor (deferred): closing the drawer by the scrim does not return focus to the menu button.
- Task 6: minor (deferred): opening a client result resets the staff customer filter silently; ?q= stays in the URL so reload repeats an audited search.
- Task 6: minor (deferred): useUnackedAlerts swallows fetch errors and downloads up to 1000 alert rows to count them.
- Task 6: minor (deferred): no test for live-status transitions, gnc.rail persistence, or viewer without customer select.
- Task 6: minor (deferred): en.ts nav.unacked plural wrong for 1.
- Task 6: minor (deferred): device search rows lack sysName (spec §7) — Task 3 API shape has none.
- Task 7: minor (deferred): links overlap scaled-up collapsed/external nodes at low zoom (hit-line cut not divided by the 1/k scale).
- Task 7: minor (deferred): wheel vs trackpad heuristic misfires on fast vertical swipes and small-delta mice.
- Task 7: minor (deferred): no touch pinch; touch-action none blocks browser pinch; a second finger restarts the drag.
- Task 7: minor (deferred): side panel far away in tab order after Enter on a node; Escape inside the panel does not close it.
- Task 7: minor (deferred): focused links not scrolled into view; 35% accent focus stroke likely below 3:1.
- Task 7: minor (deferred): searched node stays highlighted after another node is selected.
- Task 7: minor (deferred): legend has no Flapping entry; unused string map.legend.noNote; Save disabled while saving without a reason.
- Task 7: minor (deferred): no tests for exactly 60 nodes, merged link status/util, or layout(savedPositions(p)) == p; smoke does not exercise arrange/save.
- Task 7: minor (deferred): programmatic focus after zoom expansion can pan the view to the first device; activate and the focus effect pick "first device" differently on ties.
- Task 8: minor (deferred): strip shows "0 sudah diakui" when /alerts fails (leave the note out when alerts.data is undefined).
- Task 8: minor (deferred): dead code groupEvents/EventGroup (dashboardData.ts) and .log-devs CSS.
- Task 8: minor (deferred): Akui stays enabled while its request is in flight (double click → error toast).
- Task 8: minor (deferred): repeated "Tangani"/"Akui" accessible names per row (add aria-describedby to the row title).
- Task 8: minor (deferred): smoke does not assert Tangani navigation, Akui by permission, or root-cause/Diakui wording.
- Task 9: minor (deferred): location count includes empty locations; summary expression hard to read and leaves a trailing space.
- Task 9: minor (deferred): unknown ?parent= with platform_admin and no ?tenant= leaves the Select on "Memuat…" and sends the bad id.
- Task 9: minor (deferred): switching to "Pindai subnet" discards what was typed in the single-device form.
- Task 9: minor (deferred): required customer Select has no aria-required (the * is aria-hidden); empty customer Select lacks the building icon.
- Task 9: minor (deferred): edit Modal + DeviceForm wiring duplicated in Devices.tsx and DeviceDetail.tsx; "omit parent_id when hidden" has no committed test.
- Task 9: minor (deferred): a URL-prefilled parent stays in the add form when the device list fails to load (guard effect returns early without data).
- Task 10: minor (deferred): Port aktif tile note wraps to three lines at 1366 and mobile (needs nowrap or move under value).
- Task 10: minor (deferred): tile sparklines not on a fixed 24 h window (pass [now-86400, now]); isolated samples draw no stroke.
- Task 10: minor (deferred): down vs idle ports differ by colour plus label only; utilisation bar under 1 px (min-width 3px).
- Task 10: minor (deferred): silent failures — error-total "—", sensors.error hides strip and leaves Grafik/Sensor loading, TileSpark failure, events.error drops reboot lines.
- Task 10: minor (deferred): Chart setCursor re-runs marks() and JSON.stringify on every pointer move; memoise.
- Task 10: minor (deferred): side groups of ≤4 follow ifIndex so SFP lands left of ether ports; 48-port group wraps to four rows at 1366.
- Task 10: minor (deferred): PortsTab duplicates utilisation maths (utilPercent exists); live-update filtering and lazy tooltip fetch untested.
- Task 10: minor (deferred): port tooltip can still cover a neighbouring port (stacked units bottom row opens over next unit; flip near viewport bottom).
- Task 11: minor (deferred): Selesai capped at 500 and ordered by started_at (API orders by started_at DESC); a long outage just recovered can be missing; count stops at 500 silently.
- Task 11: minor (deferred): failed ack (409) does not reload the row; Akui not disabled in flight (double-click → error toast). Pre-existing.
- Task 11: minor (deferred): i18n keys col.severity and col.alert now unused; smoke never exercises Akui or a viewer on /alerts; /alerts rows show no location.
- Task 12: minor (deferred): Rules on/off switch disabled with no reason for non-editable rules (kept quirk); read-only poller kind Segmented does not look disabled.
- Task 12: minor (deferred): Rules blocking logic untested (no pure helper); while /pollers/available loads or fails, editing a poller rule says "Pick a poller".
- Task 12: minor (deferred): noLegacy guard scans only .tsx; re-adding a banned class under styles/ lifts the ban.
- Task 12: minor (deferred): reason markup duplicated in FormActions, FormFoot and PollerForm; Profile imports layout pieces from DeviceForm — move into the kit.
- Task 12: minor (deferred): required Selects lack aria-required; reason linked only to a disabled button.
- Task 12: minor (deferred): "Hapus pencarian" on Cari klien clears only the text, not the source filter or the "gone" checkbox; .seg button.on outline-offset lost; RuleTemplates table not re-indented.
- Task 13: minor (deferred): useLive trailing debounce can starve under events <2 s apart (60 s poll limits staleness); flash replays if the screen rotates mid-animation; raw notification title repeats the device name and wraps; busiest-link value "0 masuk" has no unit; no box for unknown devices; keyboard/flash/clipping untested.
- Task 13: minor (deferred): a new warning can still be off screen (flash unseen) when enough critical alerts sit above it.
- Task 13: minor (deferred): fonts.ready callback lacks an unmount guard (harmless in React 19); resize changes clipping only on the next 1 s render; measure rewrites visibility on every child each render.
- Task 14: minor (deferred): seed silently skips a missing device and still prints "seed ok"; smoke matrix uses fixed 1500 ms sleeps for five pages; privacy check looks only for the hostname, not cisco's IP.
- Final: minor (deferred): sensor-strip sparkline `now` recomputed on every re-render while data is fetched once, so on a page left open older points drift left past the svg (overflow visible) ~3.7 px/hour (SensorStrip.tsx:33, panels.css:212).
- Final: minor (deferred): collapsed-site node names ("customer, location") can be shortened to ~8 letters, so sites of one customer look alike; siteLabel location fallback not applied to collapsed nodes (NetworkMap.tsx:407).
- Final: minor (deferred): client-side event-log TITLE_KIND mirrors Go kindLabel with no cross-check test; a Go label change falls back to the raw all-caps title (dashboardData.ts:35).
- Final: minor (deferred): map label collision check room() only looks at horizontal neighbours and is O(n²) per render (NetworkMap.tsx:244).
- Final: minor (deferred): review M10 — clients.search audit row per debounced type-ahead with client hits (kept by ruling).
