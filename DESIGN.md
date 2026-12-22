# DESIGN.md — GNC NMS

The single source of truth for how the GNC NMS web UI looks and behaves.
If `web/src/styles.css`, `web/src/theme.ts` or a component drifts from this
file, this file wins.

## Context

- **Artifact:** operational dashboard and admin tool (NOC monitoring).
- **Users:** GNC NOC engineers watching many customers at once; customer
  network admins and viewers watching their own network. They know routers,
  switches, patch panels and racks better than they know web apps.
- **Primary job:** see within seconds which device is down and act on it
  (open it, acknowledge the alert). Everything else is secondary.
- **Language:** Indonesian first, English available. Times in WIB.
- **Adjectives:** tegas (decisive), teknis (technical), tenang (calm),
  terbaca sekejap (glanceable).
- **Essence:** rack, label, lampu (rack, label, LED).

## Aesthetic

**Borrowed form: the patch panel in a network rack.** A charcoal 1U
faceplate, rows of RJ45 jacks, one status LED per port and a white
label-maker strip under each port with its hostname. Network engineers read
this layout every day; here it is the status overview.

It refuses the category default: no white rounded cards on grey, no
big-number KPI row, no pill badges with a coloured side bar.

**Signature move:** the dashboard opens with the rack. One faceplate per
customer site (tenant + location). Each device is a port at a fixed
position (sorted by hostname, never reordered by status), so the NOC learns
where a device lives and spots a red LED in the same place every time.

The LED is the one status mark across the whole product: rack ports,
device tables, alert lists, the event log, the alert count in the
navigation and the live connection indicator all use the same LED glyph
next to the status word. The label-maker strip is the second motif: rack
labels, the product name in the rail and the active navigation item (the
page you are on is labelled, the way a port is).

## Typography

- **UI:** Barlow (OFL, self-hosted via `@fontsource/barlow`), weights 400,
  500, 600. DIN-like proportions, the face of equipment labels and signage;
  narrow enough for dense tables.
- **Identifiers:** JetBrains Mono Variable (OFL, self-hosted) only for
  values an engineer reads character by character or copies: IP addresses,
  interface names, serial numbers, MAC addresses, OIDs, and the hostname on
  rack labels. Never for headings or prose.
- **Scale:** ratio 1.2 on a 14px base (dense dashboard): 12, 14, 17, 20, 24.
  h1 24/1.2 600, h2 17/1.3 600, body 14/1.5 400, small 12/1.4.
- Sentence case everywhere; no all-caps labels, no eyebrows above headings.
- Figures use tabular numerals.

## Color

Authored in OKLCH; hex is what `theme.ts` and the chart canvas use.

| Role | OKLCH | Hex | Use |
|---|---|---|---|
| page | 0.948 0.006 240 | #EAEEF1 | app background (aluminium) |
| surface | 0.992 0.002 240 | #FBFDFE | tables, forms |
| line | 0.865 0.008 240 | #CED3D7 | 1px rules and edges |
| lineSoft | 0.925 0.006 240 | #E3E7EA | rules between table rows |
| lineStrong | 0.78 0.008 240 | #B4BABF | input borders, hovered outlines |
| sunken | 0.966 0.004 240 | #F3F5F7 | table heads, disabled fields, row hover |
| hover | 0.912 0.008 240 | #DFE4E8 | hover fill of quiet controls |
| ink | 0.235 0.012 250 | #1A1F24 | text |
| muted | 0.50 0.012 250 | #5E646A | secondary text (5.1:1 on page) |
| rack | 0.255 0.008 250 | #202327 | faceplates, navigation rail |
| jack | 0.17 0.006 250 | #0D1012 | port openings |
| rackInk | 0.86 0.01 250 | #CCD2D7 | text on rack |
| rackMuted | 0.68 0.01 250 | #94999E | secondary text on rack |
| label | 0.985 0 0 | #FAFAFA | label-maker strips |
| accent | 0.53 0.10 185 | #007E73 | primary buttons, focus ring (GNC teal) |
| accentInk | 0.47 0.095 185 | #006B62 | link text and accent hover (5.5:1 on page; accent itself is only 4.3:1 there) |

Status uses two tones per state: a bright LED tone (on the dark rack) and a
darker text tone (on light surfaces, ≥ 5:1).

| State | LED | Text | LED behaviour |
|---|---|---|---|
| up | #4BC957 | #27762F | steady green |
| warning | #FAB72A | #8C5D00 | steady amber |
| down | #F54842 | #BE2323 | steady red |
| flapping | #E652A3 | #A42C71 | blinks (static half-split with reduced motion) |
| unreachable | #36383B | #5E646A | off, with a grey ring |
| unknown | ring #82878C | #5E646A | hollow ring |

Severity: critical = down red, warning = warning amber, info = #006C9D.

Distribution: neutrals (page, surface, rack) carry ~90% of the screen;
status colours appear only where they carry meaning; the teal accent only
on actions. Colour is never the only signal: every LED sits next to a
status word or has it in its accessible name, and non-up ports print the
status on their label.

## Spacing, radius, shadow

- Spacing base 4px: 4, 8, 12, 16, 24, 32, 48. Tight inside a group (4–8),
  generous between sections (24–32).
- Radius: 2px (ports, labels, tags) and 4px (controls, panels). Nothing
  rounder. LEDs are round because LEDs are round.
- No drop shadows. Edges are 1px `line` rules; faceplates get a 1px darker
  bottom edge like folded sheet metal.

## Layout and composition

- Shell: charcoal rail (216px) in the same material as the faceplates;
  thin top bar with the customer picker and the live LED. The rail is a
  grid column that runs the full height of the page, with its menu and
  account block sticky inside it; it is not `position: fixed`, which left
  the charcoal short of the bottom in full-page captures.
- Dashboard (12 columns): page title with a one-line status sentence
  ("1 perangkat down, 5 up, 1 alert terbuka" — each part links to its
  filtered list) → the rack, full width → below it two balanced columns:
  left 7 "Perlu tindakan" (deduplicated per device) and "Port tersibuk",
  right 5 "Log kejadian" (consecutive identical events grouped).
- Device detail: name, status, IP and customer → the facts as a spec
  plate (label over value, ruled top and bottom, no cell boxes) → tabs.
  The graphs tab lists every metric with its latest value and a sparkline
  on the left (264px) and draws one wide chart of the picked metric on the
  right, instead of a grid of identical chart cards.
- Login: the left half is rack material with the product's label strip,
  one sentence about the product and a row of unlit jacks; the right half
  is the form. No status is shown before sign-in.
- Sections are separated by rules and whitespace, not by cards.
- Mobile: the rack wraps its ports; columns stack in the order above; the
  metric list folds into two columns above the chart; the label strip moves
  from the hidden rail into the top bar (charcoal strip, light text).

## Components and states

- **Faceplate:** site name and "n dari m up" on the first line, customer
  name below it when all customers are shown; rack-ear slots at both ends.
  Faceplates share a rack shelf and grow by port count.
- **Port:** jack + LED + label. The label reads hostname, then the IP when
  up or the status word when not. States: default, hover (faint light fill),
  focus (2px light ring around the whole port), disabled (dimmed label,
  hollow LED, "nonaktif"). The port is a link to the device; accessible
  name = hostname, IP, status.
- **Needs-action row:** status, device (IP and customer below), problem
  (severity tag, reason or alert title, "sejak … lalu"), and "Tangani" for
  firing alerts. Rows, not a wide table, so they reflow on phones.
- **Event log line:** time, an LED for the state the event moved the
  device into (hollow for neutral events such as reboots), the message,
  and the devices it happened to.
- **Metric row:** metric name, latest value (tabular), and a sparkline of
  the peak across the selected time range, scaled to that range so recent
  data sits at the right end, as in the chart. The picked row takes the
  chart's surface and joins it like a tab; its name turns ink 600 and its
  sparkline accent. Unpicked rows sit on `sunken`. `aria-pressed` marks the
  picked row.
- **Facts:** `dt` 12px muted over `dd` 500; empty values show a muted "—".
- **Port utilisation:** flat meter behind the percentage; amber from 80%.
- **Led:** `<Led status>` 10px circle; never used without text or an
  accessible name.
- **Buttons:** primary filled accent, secondary 1px outline, tertiary text.
  Ranked by importance; destructive actions are tertiary red text with a
  confirm dialog.
- **Tables:** text left, numbers right with tabular numerals, 1px rules,
  identifiers in mono.
- **Severity tag:** severity word in its text colour on a faint tint of the
  same hue, 2px radius. No side borders.
- **Alert titles** are shown without the leading emoji that chat messages
  carry (`plainTitle`).
- **Poller form:** edited in place of the list (the field rows and the test
  table do not fit a dialog), in three panels: the poller, its fields, where
  it runs, then "Uji di perangkat". Each field row is a 4-column grid (name,
  type, OID, unit) with the formula and, for enums, the value list on full
  rows below, and the graph and hide checkboxes on the last row. Server
  errors appear under the input they name (`field-err`, down colour, 12px).
  Built-in pollers show the same form disabled, with "Salin dan ubah".
- **Tabel block:** one panel per poller on the device page: name, "diperbarui
  ... lalu", a warning-tinted "dibatasi" tag when rows were capped, a staff-only
  error line, and a plain table of the visible fields (numbers right-aligned
  with their unit, the row label in 600).
- **Walk panel:** staff only, opened from "SNMP walk" in the device header as
  an inline panel above the tabs (the OID, name, type and value table is too
  wide for a dialog); each row offers "Buat poller dari baris ini".
- **Neutral tag:** `.tag` uses the severity tag's shape in muted ink
  ("bawaan"); `.tag-warn` and `.tag-down` reuse the status colours.
- **Klien tab:** on the device page, shown once the device has clients or a
  client source; its count is the connected clients. One filter row (search
  box for MAC, IP or name; a segmented control of sources, "Semua" first,
  each with its count and only sources that have rows; the "tampilkan yang
  sudah putus" checkbox) over a plain table: status (up or hollow LED with
  "terhubung" or "putus"), name or user, IP and MAC in mono, source, expiry
  and last seen. A connected row whose last sighting is older than 15 minutes
  shows the unreachable LED (off, grey ring) with "data lama" instead; a
  disconnected row whose lease has not run out shows "—" as its expiry. A
  source whose last fetch failed adds one line in the down colour above the
  table with the time of its last data; a source not refreshed for 15 minutes
  without failing adds one in the warning text colour ("Belum diperbarui
  sejak itu."). The date is left out for data from today (WIB). When the
  device has DHCP pools, a compact "Pool DHCP" block sits above the table:
  one row per pool with its name in mono, "{used} dari {size} alamat" and the
  port-utilisation meter with the share to one decimal ("90.9%"), amber from
  90%.
- **Cari klien page:** the same filters as a search form with a source select
  and a primary "Cari" button. Nothing is sent while typing, because staff
  searches are audited, and the subtitle says so to staff. Results reuse the
  Klien table with a "Perangkat" link and, for staff viewing all customers,
  "Pelanggan".
- **Credential kind picker:** the add-credential dialog starts with a "Jenis"
  select (SNMP or RouterOS API) that swaps the fields below it. RouterOS shows
  user, password, connection mode (the plain mode carries "Hanya untuk jalur
  VPN" as field help), port, and the router setup commands folded in a
  `details` block. The list shows both kinds in one table with a "Jenis"
  column.
- Empty, loading and error states are written as directions, not mood.
  An empty list says what to add and why, and carries the add button
  itself; the page-head button appears once the list has rows.

## Motion

- Only the flapping LED blinks (state is genuinely changing), 1s steps.
- Hover/focus colour changes 120ms ease-out; nothing slides or bounces.
- `prefers-reduced-motion`: no blinking; flapping shows a split LED.

## Iconography

No icon set. Status is the LED; navigation is words. The only glyphs are
the LED, the chevron of the back link and the menu button on mobile (an
inline three-line SVG, not a text glyph).

## Imagery and illustration

None. The rack is drawn with CSS from real device data; no illustrations,
no stock imagery.

## Dark mode

Out of scope for now. The rack and rail are already dark; a full dark mode
must be designed from these tokens (elevation by lightness), not inverted.

## Accessibility

WCAG 2.2 AA: text pairs above are ≥ 4.5:1; focus is a visible 2px ring
(light on the rack, accent on light surfaces); every port and LED has an
accessible name with the status word; targets ≥ 24px; keyboard order
follows the rack left to right, top to bottom.

## Tokens (source of truth)

`web/src/theme.ts` (hex values pushed into CSS custom properties) and the
`:root` block of `web/src/styles.css` (font, spacing, radius).

## Implementation notes

- Fonts ship as files (Vite `assetsInlineLimit: 0`): the server CSP
  refuses `data:` URLs.

## Slop audit

Checked on 2026-12-20 against every page (login, dashboard, devices,
device detail with graphs, ports, sensors and events, add device, alerts,
rules, channels, credentials, customers, users, profile) at 1440px and on
an iPhone 13 viewport, and by grepping `web/src`.

| Tell | Result |
|---|---|
| Emoji or text glyphs as icons | None. Alert titles strip the emoji chat messages carry; the menu button is an SVG. |
| All-caps eyebrow labels, tracked-out labels | None. No `text-transform`; the only letter-spacing is 0.02em on the label strip. |
| Middle-dot meta strings, "→" on links, "WORD — fragment" labels | None in UI strings. |
| KPI triptych / big-number tiles | None. Totals are one sentence whose parts link to filtered lists. |
| Uniform card grids | None. The seven identical chart cards on device detail were replaced by the metric list and one chart. |
| Side-tab accent borders | None. The old event timeline with coloured left borders was removed; selection uses surface and weight. |
| Drop shadows, gradient washes | None. Box-shadows left are focus rings and the LED glow on the dark faceplate; gradients only draw the jack contacts, the empty-chart grid and the reduced-motion flapping LED. |
| Dashed "drop zone" empty states | None. Empty states use a solid rule and carry their action. |
| Fake data as decoration | Removed. The login page's status ribbon (made-up up/warning/down shares) became a row of unlit jacks. |
| Monospace for generic small labels | Mono is only for identifiers: IP, CIDR, interface names, serials, hostnames on rack labels. |
| One radius everywhere | Two radii by role: 2px for tags, ports and labels; 4px for controls and panels. |

Known gaps, accepted for now:

- uPlot's legend keeps its own table layout and bold weight.
- Dark mode is not built (see above).

## Changelog

- 2026-12-18: direction A (patch panel) chosen by the user; tokens,
  typography and dashboard defined.
- 2026-12-18: dashboard built. Link text moved to accentInk and warning
  text to #8C5D00 for contrast on page; neutral tokens added; active nav
  is a label strip instead of an LED.
- 2026-12-20: every page converted. Device detail got the metric list
  with sparklines and one wide chart; facts became a spec plate; port
  utilisation turns amber from 80%. Empty states carry their action and
  say what to add. Alert rows show only the first line of the alert body.
  Login lost the fake status ribbon. Dead timeline, compact-table and
  `.dot` styles removed. Slop audit filled in.
- 2026-12-21: rail made a full-height grid column with sticky contents;
  device names in the device list no longer wrap.
- 2026-12-21: SNMP pollers (stage 1a): poller form, Tabel blocks, walk
  panel and the neutral tag added; radios share the checkbox size.
- 2026-12-22: active clients (stage 1c): the Klien tab, the Cari klien page
  and the credential kind picker added.
- 2026-12-22: Klien tab: "Pool DHCP" block, "data lama" rows and the
  not-refreshed line; plain-mode devices say they have no pin.
