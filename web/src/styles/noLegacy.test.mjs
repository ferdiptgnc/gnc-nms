// Guards the move away from the old patch-panel design: no native <select>,
// none of its class names, and no import of its stylesheet.
import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const styles = dirname(fileURLToPath(import.meta.url));
const src = join(styles, "..");

// The class selectors of the old web/src/styles.css, plus the patch-panel names
// it was designed around. A name the new stylesheets define is in use again and
// is taken off the list below (.jack is the port of the new faceplate).
const OLD = `action action-act action-host action-problem actions al-resolved all-good back bad big brand
brand-mark btn btn-block btn-danger btn-primary btn-quiet btn-rail btn-small chart chart-bar chart-empty
chart-plot check checks content danger dash-cols dash-head dash-section dev-head dev-reason dev-sub empty
facts field field-err field-warn field-wide filters form form-actions form-grid graphs hot icon-btn jack
job job-done job-failed job-pending job-running label label-ip lang-switch led led-down led-flapping
led-strip led-unknown led-unreachable led-up led-warning linkish live live-text loading log log-devs
log-msg login login-form login-jacks login-main login-pitch login-side main md me-link me-name me-role
menu-btn metric metric-name metric-value metrics modal modal-body mono muted narrow nav-count nav-group
nav-link nav-open nav-title note note-err nowrap num on page-actions page-head page-sub panel patch pf
pf-cap pf-field pf-flags pf-inline pf-label pf-result pf-set pf-test pick-list pin-status plate
plate-count plate-head plate-ports plate-site plate-tenant po-mib-head po-status pool-list pools port
port-chart port-face port-off ports problem ptable-head ptables r rack rail rail-foot rail-inner row-off
row-on ru-templates ru-templates-help scrim search seg sev sev-critical sev-warning shell small spark
sr-only st-down st-flapping st-unknown st-unreachable st-up st-warning status status-line strong sub
switch tab tab-count table table-wrap tabs tag tag-down tag-warn tenant-fixed tenant-pick toast toast-err
toasts topbar topbar-brand topbar-right u-legend u-marker u-select uplot util util-bar walk walk-form
walk-head walk-rows walk-value`.split(/\s+/);

function files(dir, ext) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name), ext) : e.name.endsWith(ext) ? [join(dir, e.name)] : [],
  );
}

const defined = new Set(
  files(styles, ".css").flatMap((f) => {
    const css = readFileSync(f, "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    return [...css.matchAll(/([^{}]+)\{/g)].flatMap((m) => [...m[1].matchAll(/\.([a-zA-Z][\w-]*)/g)].map((c) => c[1]));
  }),
);
const banned = new Set(OLD.filter((c) => !defined.has(c)));

/** The source of the value after `className=`: a quoted string or a balanced {…}. */
function valueAt(code, at) {
  const first = code[at];
  if (first === '"' || first === "'") return code.slice(at, code.indexOf(first, at + 1) + 1);
  if (first !== "{") return "";
  for (let i = at, depth = 0; i < code.length; i++) {
    if (code[i] === "{") depth++;
    else if (code[i] === "}" && --depth === 0) return code.slice(at, i + 1);
  }
  return "";
}

/** Every whole class token a className value can produce. */
function classTokens(value) {
  // A string that is only compared with is not a class.
  const expr = value.replace(/[=!]==?\s*(["'])[^"']*\1/g, "");
  const literals = [...expr.matchAll(/(["'`])((?:(?!\1)[\s\S])*)\1/g)].map((m) => m[2]);
  return literals.flatMap((text) => {
    const inner = [...text.matchAll(/\$\{([^{}]*)\}/g)].flatMap((m) => classTokens(m[1]));
    return [...text.replace(/\$\{[^{}]*\}/g, "- -").split(/\s+/), ...inner];
  });
}

const sources = files(src, ".tsx").map((f) => ({ name: relative(src, f), code: readFileSync(f, "utf8") }));

test("class tokens are read whole", () => {
  assert.deepEqual(classTokens('"face-block rack"'), ["face-block", "rack"]);
  assert.ok(classTokens('{on ? "a plate" : `b ${x ? "c" : ""}`}').includes("plate"));
  assert.ok(!classTokens('{locale === "port" ? "on" : ""}').includes("port"));
});

test("no native <select>", () => {
  assert.deepEqual(sources.filter((f) => /<select[\s>/]/.test(f.code)).map((f) => f.name), []);
});

test("no class of the old design", () => {
  const found = sources.flatMap((f) => {
    const used = [...f.code.matchAll(/className\s*=\s*/g)].flatMap((m) => classTokens(valueAt(f.code, m.index + m[0].length)));
    const old = [...new Set(used.filter((c) => banned.has(c)))];
    return old.length ? [`${f.name}: ${old.join(" ")}`] : [];
  });
  assert.deepEqual(found, []);
});

test("the old stylesheet is gone", () => {
  assert.ok(!existsSync(join(src, "styles.css")), "src/styles.css still exists");
  const importing = files(src, ".tsx").concat(files(src, ".ts")).filter((f) => /["'][./]*\/styles\.css["']/.test(readFileSync(f, "utf8")));
  assert.deepEqual(importing.map((f) => relative(src, f)), []);
});
