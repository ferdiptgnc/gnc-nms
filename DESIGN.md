# DESIGN.md — GNC NMS

The single source of truth for how the GNC NMS web UI looks and behaves. If
the CSS, `web/src/theme.ts` or a component drifts from this file, this file
wins. It follows section 6 of
`docs/superpowers/specs/2026-12-23-tahap2-tampilan-advance-design.md`; the
mockups are in `docs/superpowers/specs/assets/2026-12-23-tahap2/`.

## Context

- Operational dashboard and admin tool for network monitoring.
- Users: GNC NOC engineers watching many customers; customer admins and
  viewers watching their own network.
- Primary job: see within seconds what is down and act on it.
- Language: Indonesian first, English available. Times in WIB.
- Character: calm and dense. White panels on a light page, a navy rail, one
  teal accent for actions, status colour only where it carries meaning.

## Colour

| Role | Value |
|---|---|
| Page | `#F3F5F8` |
| Panel | `#FFFFFF`, 1px border `#E3E8EE` |
| Control border | `#CBD2DC` |
| Navigation rail | `#0B2545` (GNC navy) |
| Primary action, focus, links | `#0B7A72` (hover `#09655F`) |
| Text: primary / secondary / muted | `#101828` / `#344054` / `#5E6B7D` |

| Status | Dot, ring, bar | Text | Background |
|---|---|---|---|
| Down | `#D92D20` | `#B42318` | `#FEF3F2` |
| Warning | `#F79009` | `#B54708` | `#FFFAEB` |
| Up | `#17B26A` | `#067647` | |
| Unreachable, unknown | `#98A2B3` | `#475467` | |
| Flapping | `#DD2590` | `#C11574` | |

Unknown (never polled) is a hollow ring. Flapping blinks. Severity: critical
is down, warning is warning, info is `#175CD3`. Bright tones are never used
for text, and status is never shown by colour alone.

Chart series, in this fixed order: `#257de0`, `#f47230`, `#00b894`,
`#6a4ce2`, `#ee7fac`. Another order fails the palette check (orange next to
magenta). Every chart has a legend that shows the latest values.

### NOC screen (dark)

| Role | Value |
|---|---|
| Background | `#07111F` |
| Panel | `#0F1E33`, border `#1C2F4B` |
| Text / muted | `#E6EDF7` / `#8EA3BF` |
| Status | the same status colours; light tones for text |
| Charts | `#338ced`, `#e76624` |

### Port faceplate (device page)

The face is `#1D2939` with text `#D0D5DD`. Colour is the higher of inbound and
outbound utilisation; a bar along the bottom of a port shows the same share, so
it never rests on colour alone. The legend is always shown.

| Port | Fill, border, number |
|---|---|
| Under 10% | `#D1FADF`, `#6CE9A6`, `#054F31` |
| 10 to 50% | `#75E0A7`, `#32D583`, `#053321` |
| Over 50 to 80% | `#FEC84B`, `#F79009`, `#4E1D09` |
| Over 80% | `#D92D20`, `#F97066`, white |
| Not connected | `#EAECF0`, `#CBD2DC`, `#475467` |
| Admin down | none, dashed `#98A2B3` |
| Unknown speed | white, dotted `#98A2B3`, `#344054` |

Device charts draw reboot, down and up events as dashed vertical lines, open
alert periods as `#FEF3F2` bands and the alert threshold as a dashed `#D92D20`
line with its label at the left.

## Typography

- IBM Plex Sans 400, 500, 600, 700 for all text.
- IBM Plex Mono only for IP addresses, MAC addresses, interface names and
  timers.
- Scale: 12, 13, 14 (body), 16 (panel titles), 20, 24 (page titles), 40 (NOC
  screen figures only).
- Sentence case. No all-caps labels. Tabular numerals.

## Icons

Tabler outline, stroke 1.75, size 18 in the rail and 16 in buttons, imported
only through `components/icons.ts`. An icon sits next to a label; an
icon-only button has an `aria-label` and a tooltip.

## Shape, spacing and depth

- Spacing base 4px: 4, 8, 12, 16, 24, 32, 48.
- Radius: panels 10, controls 8, tags and menu rows 4. Dots and count badges
  are round.
- No shadows, except on floating menus, listboxes and tooltips. No gradients.

## Shared components

Exported from `components/ui.tsx`.

- **Panel:** head (title, short note, actions on the right) over a body;
  `flush` for tables and lists.
- **StatusStrip:** one panel cut into segments (label with status dot, large
  value, note). A segment with a link filters a list; a down segment with a
  value above zero is tinted.
- **Table:** text left, numbers right; rows with a problem get the status
  background, and the status word stays in a cell.
- **Segmented:** one of a few views or filters, with optional count and dot.
- **Select:** replaces native selects. Listbox with arrows, Home, End, Enter,
  Esc and type-ahead; optional search box and groups.
- **Menu:** a button with a list of actions; arrows move, Esc closes and
  returns focus; destructive items in down text.
- **Tooltip:** hover and keyboard focus; Esc dismisses it.
- **Tabs:** never scroll; tabs that do not fit move into a "Lainnya" menu,
  which shows the selected tab's name when it is one of them.
- **Breadcrumb, Sparkline, count badge** (`.badge`), **Led.**
- **Empty state:** what to add and why, with the button that does it.
- **Buttons:** primary filled teal, secondary outlined, quiet text.
  Destructive actions ask for confirmation.

## Interface copy

Plain sentences, clear verbs; a button names its result ("Tambah perangkat",
"Akui"). A disabled button always has its reason next to it ("Pilih
pelanggan dulu untuk menyimpan."). Every string exists in `i18n/id.ts`
(canonical) and `i18n/en.ts`.

## Layout

Pages use the full width with 32px padding. Forms are a two-column grid
inside a panel.

The rail is 240px (64px as icons), the top bar 60px on white. On the rail:
current page `#173A63` with its icon in `#2CC5B5`, text `#D5DEEA`, group
names `#8FA2BF`. Ctrl K or `/` focuses the global search.

| Width | Shell |
|---|---|
| 1280px and up | Full |
| 768 to 1279px | Rail collapses to icons |
| Below 768px | Rail is a drawer |

## Motion

Motion only answers a user action, plus one flash when a new alert arrives on
the NOC screen and the blink of a flapping dot. With
`prefers-reduced-motion` nothing animates or blinks.

## Accessibility

Visible keyboard focus everywhere, AA text contrast, every action reachable
by keyboard, reduced motion respected, status never by colour alone.

## Behaviour that pages keep

- Device lists keep a stable order and do not jump with status changes.
- Alert titles are shown without the emoji chat messages carry
  (`plainTitle`).
- Consecutive identical events are one line in an event log.
- Clients: a connected row not seen for 15 minutes reads "data lama"; a
  failed source adds a down-coloured line with the time of its last data, a
  stale one a warning-coloured line. Client search sends nothing while
  typing, because staff searches are audited, and the page says so.
- Poller form: server errors appear under the input they name; built-in
  pollers are shown disabled with "Salin dan ubah".
- SNMP walk is staff only and opens inline, not in a dialog.

## Anti-template checklist

Run before calling any page done.

- [ ] No identical card grids.
- [ ] No all-caps eyebrows.
- [ ] No gradients.
- [ ] No "A · B" meta strings.
- [ ] No monospace outside IP, MAC, interface names and timers.
- [ ] A reason next to every disabled button.
- [ ] No emoji or text glyphs as icons.
- [ ] No shadows except on floating layers.
- [ ] No fake or empty data as decoration.

## Tokens

Colours: `web/src/theme.ts`, pushed as CSS custom properties. Type, radius,
spacing and depth: `web/src/styles/tokens.css`. Fonts ship as files (Vite
`assetsInlineLimit: 0`) because the server CSP refuses `data:` URLs.

Styles: `web/src/styles/`, loaded in the order `main.tsx` imports them.
`styles/noLegacy.test.mjs` keeps out native selects and the class names of the
previous design.
