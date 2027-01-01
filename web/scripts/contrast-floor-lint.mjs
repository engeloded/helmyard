// WCAG-AA contrast-floor token-lint (guardrail-ratchet) — SessionBay edition.
//
// Adapted from frontend/scripts/contrast-floor-lint.mjs. SessionBay keeps its OWN
// copy (the two apps do not share code) re-rooted to this web tree, with the
// frontend visual-baseline-manifest breadth machinery dropped (SessionBay has no
// such manifest) and the `--success`/`--positive` emerald affordance added.
//
// Light-mode parity depends on every foreground/background token PAIR clearing
// the WCAG-AA floor in BOTH :root (light) and .dark — so light mode is a real
// design deliverable, not a naive recolor that quietly drops legibility. This
// lint reads the token VALUES out of `src/index.css` (the canonical token home),
// computes the WCAG 2.x contrast ratio for each declared semantic pair, scans
// the migrated source for `text-<token>/NN` opacity variants, and FAILS if any
// pair or variant is sub-floor.
//
// AA floors (WCAG 2.1):
//   * normal body text:        4.5 : 1
//   * large text / UI accents: 3.0 : 1
//
// The detection core (HSL->relative-luminance, contrast ratio, the pair table)
// is exported PURE so it is unit-tested without spinning up a browser. The CLI
// reads index.css, evaluates every pair, prints a table, and exits non-zero on a
// failure (demonstrated to fail a deliberately sub-floor token in the unit suite).

import { readFileSync, readdirSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";
import path from "node:path";
import { STATUS_PAIRS, unsoundStatus } from "./status-tokens.mjs";

const WEB_ROOT = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
export const INDEX_CSS = path.join(WEB_ROOT, "src", "index.css");
export const SRC_DIR = path.join(WEB_ROOT, "src");

// The semantic foreground/background token pairs that carry TEXT or a legible
// UI accent and therefore owe the WCAG-AA floor. Each pair is checked in BOTH
// scopes (light `:root` and `.dark`). `floor` is the AA threshold for that pair's
// role.
//   - body pairs (4.5): a foreground rendered as normal-size text on its background.
//   - the words on a filled button are as small, so they owe the same.
//
// `--success`/`--positive` is the emerald/healthy affordance (active status,
// healthy checks, positive outcomes) — modeled like --telemetry: the DEFAULT is
// dark enough in light to serve as emerald TEXT on the background (4.5) AND as a
// fill carrying --success-foreground (3.0).
export const TOKEN_PAIRS = Object.freeze([
  { name: "foreground on background", fg: "--foreground", bg: "--background", floor: 4.5 },
  { name: "card-foreground on card", fg: "--card-foreground", bg: "--card", floor: 4.5 },
  { name: "popover-foreground on popover", fg: "--popover-foreground", bg: "--popover", floor: 4.5 },
  { name: "muted-foreground on background", fg: "--muted-foreground", bg: "--background", floor: 4.5 },
  { name: "muted-foreground on muted (label on muted surface)", fg: "--muted-foreground", bg: "--muted", floor: 4.5 },
  { name: "primary-foreground on primary (button)", fg: "--primary-foreground", bg: "--primary", floor: 4.5 },
  { name: "primary on background (link)", fg: "--primary", bg: "--background", floor: 4.5 },
  { name: "secondary-foreground on secondary", fg: "--secondary-foreground", bg: "--secondary", floor: 4.5 },
  { name: "accent-foreground on accent", fg: "--accent-foreground", bg: "--accent", floor: 4.5 },
  { name: "destructive-foreground on destructive", fg: "--destructive-foreground", bg: "--destructive", floor: 4.5 },
  { name: "destructive-text on background (error body text)", fg: "--destructive-text", bg: "--background", floor: 4.5 },
  { name: "telemetry-foreground on telemetry (cyan fill)", fg: "--telemetry-foreground", bg: "--telemetry", floor: 3.0 },
  { name: "telemetry on background (what the agent does)", fg: "--telemetry", bg: "--background", floor: 4.5 },
  { name: "success-foreground on success (emerald fill)", fg: "--success-foreground", bg: "--success", floor: 4.5 },
  { name: "success on background (emerald text)", fg: "--success", bg: "--background", floor: 4.5 },
  { name: "success on success-soft (success body text)", fg: "--success", bg: "--success-soft", floor: 4.5 },
  { name: "warning-foreground on warning-soft (warn text)", fg: "--warning-foreground", bg: "--warning-soft", floor: 4.5 },
  ...STATUS_PAIRS,
  { name: "news on background (finished mark)", fg: "--news", bg: "--background", floor: 3.0 },
  { name: "news on accent (finished mark on the selected row)", fg: "--news", bg: "--accent", floor: 3.0 },
  { name: "news-text on background", fg: "--news-text", bg: "--background", floor: 4.5 },
  { name: "news-text on news-soft (finished badge)", fg: "--news-text", bg: "--news-soft", floor: 4.5 },
]);

/** The palette shown on first visit. */
export const DEFAULT_PALETTE = "bay";

/** Every `--name: value` of the css, by the rule it stands in. Comments are no declarations. */
function declarations(css) {
  const stripped = css.replace(/\/\*[\s\S]*?\*\//g, "");
  const rules = { root: {}, dark: {}, palettes: {}, darkPalettes: {} };
  const re = /:root(\.dark)?\[data-palette='([a-z]+)'\]\s*\{|(:root|\.dark)\s*\{|(\})|(--[a-z0-9-]+)\s*:\s*([^;}]+);/gi;
  let rule = null;
  let m;
  while ((m = re.exec(stripped)) !== null) {
    if (m[2]) rule = (m[1] ? rules.darkPalettes : rules.palettes)[m[2]] = {};
    else if (m[3]) rule = m[3] === ".dark" ? rules.dark : rules.root;
    else if (m[4]) rule = null;
    else if (rule) rule[m[5]] = m[6].trim();
  }
  return rules;
}

/** The palettes that the css has, the default one first. */
export function paletteNames(css) {
  return [...new Set([DEFAULT_PALETTE, ...Object.keys(declarations(css).palettes)])];
}

/** Puts the values in the place of var(--x), and does the one sum that the tokens use. */
function resolve(value, all) {
  let out = value;
  for (let depth = 0; depth < 8 && out.includes("var("); depth++) {
    out = out.replace(/var\((--[a-z0-9-]+)\)/gi, (whole, name) => all[name] ?? whole.replace("var(", "unknown("));
  }
  return out.replace(/calc\(\s*([\d.]+)\s*\+\s*([\d.]+)\s*\)/g, (_, a, b) => String((Number(a) + Number(b)) % 360));
}

/**
 * The color tokens of one palette in BOTH the :root and .dark scope, as the browser would have
 * them: { root: {name->[h,s,l]}, dark: {name->[h,s,l]} }. What is no `H S% L%` triple is left out.
 * A token that .dark does not repeat is NOT taken from :root: each mode says all of its own.
 * @param {string} css
 * @param {string} [palette]
 */
export function parseScopedTokens(css, palette = DEFAULT_PALETTE) {
  const rules = declarations(css);
  const scopes = {};
  for (const [name, own] of [["root", rules.root], ["dark", rules.dark]]) {
    const all = { ...rules.root, ...own, ...paletteRule(rules, palette, name) };
    scopes[name] = {};
    for (const token of Object.keys(own)) {
      const triple = parseHslTriple(resolve(all[token], all));
      if (triple) scopes[name][token] = triple;
    }
  }
  return scopes;
}

/** What one palette says on top of :root and .dark, for one of them. Its night rule wins over both. */
function paletteRule(rules, palette, scope) {
  return { ...rules.palettes[palette], ...(scope === "dark" ? rules.darkPalettes[palette] : {}) };
}

/** The plain numbers among the tokens, such as --glass-thin, of both scopes. */
export function parseScopedNumbers(css, palette = DEFAULT_PALETTE) {
  const rules = declarations(css);
  const numbers = (rule) =>
    Object.fromEntries(Object.entries(rule).filter(([, v]) => /^[\d.]+$/.test(v)).map(([k, v]) => [k, Number(v)]));
  const scope = (name) => numbers({ ...rules[name], ...paletteRule(rules, palette, name) });
  return { root: scope("root"), dark: scope("dark") };
}

/** Parse `"18 78% 42%"` -> [18, 78, 42]; returns null for non-HSL-triple values. */
export function parseHslTriple(value) {
  const m = /^\s*([\d.]+)\s+([\d.]+)%\s+([\d.]+)%\s*$/.exec(value);
  if (!m) return null;
  return [parseFloat(m[1]), parseFloat(m[2]), parseFloat(m[3])];
}

/** HSL (h 0-360, s/l 0-100) -> sRGB [r,g,b] in 0-1. */
export function hslToRgb([h, s, l]) {
  const sN = s / 100;
  const lN = l / 100;
  const c = (1 - Math.abs(2 * lN - 1)) * sN;
  const hp = h / 60;
  const x = c * (1 - Math.abs((hp % 2) - 1));
  let r, g, b;
  if (hp >= 0 && hp < 1) [r, g, b] = [c, x, 0];
  else if (hp < 2) [r, g, b] = [x, c, 0];
  else if (hp < 3) [r, g, b] = [0, c, x];
  else if (hp < 4) [r, g, b] = [0, x, c];
  else if (hp < 5) [r, g, b] = [x, 0, c];
  else [r, g, b] = [c, 0, x];
  const mm = lN - c / 2;
  return [r + mm, g + mm, b + mm];
}

/** sRGB channel (0-1) -> linear-light value (WCAG relative-luminance step). */
function linearize(ch) {
  return ch <= 0.03928 ? ch / 12.92 : Math.pow((ch + 0.055) / 1.055, 2.4);
}

/** WCAG relative luminance of an sRGB [r,g,b] in 0-1. */
export function relativeLuminance([r, g, b]) {
  return 0.2126 * linearize(r) + 0.7152 * linearize(g) + 0.0722 * linearize(b);
}

/** WCAG contrast ratio between two HSL triples (1..21). */
export function contrastRatio(hslA, hslB) {
  const la = relativeLuminance(hslToRgb(hslA));
  const lb = relativeLuminance(hslToRgb(hslB));
  const [hi, lo] = la >= lb ? [la, lb] : [lb, la];
  return (hi + 0.05) / (lo + 0.05);
}

/**
 * Evaluate every pair in both scopes against its floor.
 * @param {{root:object, dark:object}} scopes
 * @returns {{results:Array, failures:Array}}
 */
export function evaluatePairs(scopes) {
  const results = [];
  for (const scopeName of ["root", "dark"]) {
    const tokens = scopes[scopeName];
    for (const pair of TOKEN_PAIRS) {
      const fg = tokens[pair.fg];
      const bg = tokens[pair.bg];
      if (!fg || !bg) {
        // Fail-closed: a pair whose tokens are absent in a scope is a REGRESSION
        // (e.g. --warning-foreground accidentally deleted from .dark), not a silent
        // skip. Skipping makes this ratchet lint unable to catch a deleted token —
        // it would pass unchecked. Mirror evaluateOpacityVariants' missing-token
        // branch: record a 0-ratio failure naming the unresolved token. Every
        // TOKEN_PAIRS pair is declared in BOTH scopes today, so this only fires on
        // a real regression.
        results.push({
          scope: scopeName,
          name: pair.name,
          floor: pair.floor,
          ratio: 0,
          pass: false,
          unresolved: !fg ? pair.fg : pair.bg,
        });
        continue;
      }
      const ratio = contrastRatio(fg, bg);
      const pass = ratio + 1e-9 >= pair.floor;
      results.push({ scope: scopeName, name: pair.name, floor: pair.floor, ratio, pass });
    }
  }
  const failures = results.filter((r) => !r.pass);
  return { results, failures };
}

// --- Text on the glass and on the scene behind it -------------------------------
//
// A pane lets through what lies behind it, so no single token is its background. What counts is
// the worst place it can hang: over the plain page, over the lightest or darkest part of the scene, or in the lamp's
// amber beam, seen through the pane's thinnest and its best lit part.

/** The text that stands on a pane, on an amber pane, and right on the scene. */
export const GLASS_TEXT = Object.freeze({
  glass: ["--foreground", "--muted-foreground", "--primary", "--warning-foreground", "--destructive-text", "--success"],
  "amber glass": ["--foreground", "--muted-foreground", "--warning-foreground"],
  scene: ["--foreground", "--muted-foreground", "--primary", "--warning-foreground", "--destructive-text"],
});

const over = (top, alpha, below) => top.map((c, i) => c * alpha + below[i] * (1 - alpha));

function ratioOf(a, b) {
  const [hi, lo] = [relativeLuminance(a), relativeLuminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

/**
 * The lowest contrast of each text on each kind of surface, in one palette. A token that is
 * missing fails, as in evaluatePairs.
 */
export function evaluateGlass(css, palette = DEFAULT_PALETTE) {
  const scopes = parseScopedTokens(css, palette);
  const numbers = parseScopedNumbers(css, palette);
  const results = [];
  for (const scope of ["root", "dark"]) {
    const missing = [
      ...["--background", "--cove-glow", "--cove-near", "--signal", "--glass"].filter((t) => !scopes[scope][t]),
      ...["--amber-beam", "--glass-lit", "--glass-thin", "--amber-pane"].filter((t) => numbers[scope][t] === undefined),
    ];
    const color = (token) => hslToRgb(scopes[scope][token]);
    const surfaces = { glass: [], "amber glass": [], scene: [] };
    if (missing.length === 0) {
      const n = numbers[scope];
      const page = color("--background");
      const lights = [page, color("--cove-glow"), color("--cove-near")];
      surfaces.scene = [...lights, ...lights.map((light) => over(color("--signal"), n["--amber-beam"], light))];
      const through = (alpha) => surfaces.scene.map((light) => over(color("--glass"), alpha, light));
      surfaces.glass = [...through(n["--glass-thin"]), ...through(n["--glass-lit"])];
      surfaces["amber glass"] = through(n["--glass-thin"]).flatMap((pane) => [pane, over(color("--signal"), n["--amber-pane"], pane)]);
    }
    for (const [surface, texts] of Object.entries(GLASS_TEXT)) {
      for (const text of texts) {
        const unresolved = missing[0] ?? (scopes[scope][text] ? undefined : text);
        const ratio = unresolved ? 0 : Math.min(...surfaces[surface].map((s) => ratioOf(color(text), s)));
        results.push({ scope, name: `${text.slice(2)} on ${surface}`, floor: 4.5, ratio, pass: ratio >= 4.5, ...(unresolved && { unresolved }) });
      }
    }
  }
  return { results, failures: results.filter((r) => !r.pass) };
}

// --- Tailwind OPACITY-VARIANT contrast (the opacity-variant blind spot) ---------
//
// `evaluatePairs` only checks the token PAIRS declared in index.css at full opacity.
// But a source class like `text-foreground/50` renders the foreground token at 50%
// alpha COMPOSITED over its background — a strictly LOWER contrast than the
// full-opacity pair the table tests. So a pair that clears the floor at 100% can be
// sub-floor at /50, and the pair-only lint would pass while the rendered class fails.
//
// This evaluator closes the blind spot in two halves:
//   1. for each DECLARED opacity-variant pair, composite the fg over the bg at the
//      variant alpha in BOTH scopes and assert the floor — same math, with alpha;
//   2. SCAN the source for every `text-<token>/NN` color utility used and assert
//      each is COVERED by a declared pair — an unmodeled `text-X/NN` color is a
//      failure (uncovered), so a new sub-floor opacity variant can't slip past
//      unevaluated.

// The opacity-variant color utilities SessionBay ships, each pinned to the
// background token it is DESIGNED to sit on and the WCAG-AA floor for its role
// (4.5 body text / 3.0 large-or-accent). The alpha is read from the class (`/NN`),
// so one row covers every alpha of a given foreground->background composition. A
// token opacity variant USED in source but NOT modeled here fails closed as
// `uncovered` — a `/NN` color the floor-lint would otherwise never see: model it
// (with its real background + role floor) or drop the variant.
export const OPACITY_VARIANT_PAIRS = Object.freeze([
  {
    // faded foreground (decorative close-button icons, secondary cues) on the app
    // background.
    utility: "text-foreground",
    fg: "--foreground",
    bg: "--background",
    floor: 4.5,
  },
  {
    // faded muted-foreground (decorative labels, timestamps) on the app background.
    utility: "text-muted-foreground",
    fg: "--muted-foreground",
    bg: "--background",
    floor: 4.5,
  },
]);

// The semantic color tokens a `text-<token>/NN` utility may name (Tailwind theme
// colors from tailwind.config.ts, longest-first so `warning-foreground` wins over
// `warning`). Used by the scanner to recognize a TOKEN opacity variant (and ignore
// raw-palette `/NN` like `white/80`, which the off-token rule owns).
export const SEMANTIC_TEXT_TOKENS = Object.freeze([
  "warning-foreground",
  "telemetry-foreground",
  "success-foreground",
  "primary-foreground",
  "secondary-foreground",
  "accent-foreground",
  "destructive-foreground",
  "destructive-text",
  "popover-foreground",
  "muted-foreground",
  "card-foreground",
  "warning",
  "telemetry",
  "success",
  "primary",
  "secondary",
  "accent",
  "destructive",
  "muted",
  "foreground",
]);

// The FILL tokens — semantic colors that carry a matching `<token>-foreground`
// companion (the foreground designed to contrast with that fill). Using such a
// fill as `text-<token>` foreground while sitting on `bg-<token>` of the SAME
// token is a structural ~1:1 self-contrast bug (the fill rendered on itself);
// the `-foreground` companion exists precisely for "foreground on this fill".
// Derived from SEMANTIC_TEXT_TOKENS so it stays in sync with the token model.
export const FILL_TOKENS_WITH_FOREGROUND = Object.freeze(
  SEMANTIC_TEXT_TOKENS.filter((t) => SEMANTIC_TEXT_TOKENS.includes(`${t}-foreground`)),
);

/**
 * Scan source text for a Tailwind GROUP-VARIANT self-contrast anti-pattern:
 * `group-[.X]:<variants>:text-X` where X is a FILL token (has an `-foreground`
 * companion). The `group-[.X]` selector targets a descendant of an element
 * carrying the `.X` class, and `.X` is applied alongside `bg-X` (e.g. the
 * destructive toast root is `destructive ... bg-destructive`), so the
 * descendant's background IS `--X`; rendering `text-X` on it is the fill on
 * itself — ~1:1, the dismiss affordance is invisible. The correct foreground is
 * `text-X-foreground`. Returns [{ token, classText }] for each hit.
 *
 * This closes the gap that let the iter-2 destructive-toast close button
 * (`group-[.destructive]:text-destructive`) ship invisibly: evaluatePairs checks
 * token VALUE pairs in index.css (which contrast fine) but could not see a
 * source class that used the fill as its own foreground. A `/NN` opacity is NOT
 * required for the bug — full-opacity self-contrast is 1:1 — so the
 * opacity-variant scanner never saw it either.
 * @param {string} source
 */
export function scanGroupSelfContrast(source) {
  const hits = [];
  // group-[.X]:(<variant>:)*text-X  — the token-equality check (group selector
  // token == text utility token) is what binds the self-contrast: for the fix
  // `text-destructive-foreground` the greedy `[a-z-]+` captures `destructive-
  // foreground`, which then fails the `groupToken !== textToken` guard
  // (`destructive` != `destructive-foreground`). The trailing `(?![a-z-])`
  // anchors the match end at a token boundary (redundant under greedy matching
  // but defensive against engine backtracking differences).
  const re = /group-\[\.([a-z-]+)\]:(?:[a-z-]+:)*text-([a-z-]+)(?![a-z-])/g;
  let m;
  while ((m = re.exec(source)) !== null) {
    const groupToken = m[1];
    const textToken = m[2];
    if (groupToken !== textToken) continue;
    if (!FILL_TOKENS_WITH_FOREGROUND.includes(textToken)) continue;
    hits.push({ token: textToken, classText: m[0] });
  }
  return hits;
}

/**
 * Evaluate every source file for group-variant self-contrast. Each hit is a
 * failure (ratio 1.0 by construction — the same token value as fg and bg).
 * @param {string[]} sourceFiles  absolute paths to scan
 * @returns {{results:Array, failures:Array}}
 */
export function evaluateGroupSelfContrast(sourceFiles) {
  const results = [];
  for (const file of sourceFiles) {
    const text = readFileSync(file, "utf8");
    for (const hit of scanGroupSelfContrast(text)) {
      results.push({
        file: path.relative(WEB_ROOT, file),
        token: hit.token,
        classText: hit.classText,
        // Self-contrast: the fill token rendered as foreground on its own
        // `bg-<token>` group background is the same color -> ratio exactly 1.0.
        ratio: 1,
        pass: false,
      });
    }
  }
  return { results, failures: results };
}

/**
 * Scan source text for Tailwind text-color opacity variants of a SEMANTIC token:
 * `text-<token>/NN`. Returns [{ utility, alpha }] (deduped). Raw-palette variants
 * (`text-white/80`, `text-cyan-400/30`) are intentionally NOT matched here — the
 * off-token-color rule owns those; this lint owns the token-backed ones.
 * @param {string} source
 */
export function scanOpacityVariants(source) {
  const found = new Map();
  const re = /text-([a-z-]+)\/(\d{1,3})\b/g;
  let m;
  while ((m = re.exec(source)) !== null) {
    const token = m[1];
    if (!SEMANTIC_TEXT_TOKENS.includes(token)) continue; // raw palette -> off-token rule
    const alpha = Math.min(100, parseInt(m[2], 10)) / 100;
    const utility = `text-${token}`;
    const key = `${utility}/${m[2]}`;
    if (!found.has(key)) found.set(key, { utility, fg: `--${token}`, alpha });
  }
  return [...found.values()];
}

/** Recursively list `*.ts`/`*.tsx` files under a dir (for the source scan). */
export function listSourceFiles(dir) {
  const out = [];
  for (const entry of readdirSync(dir)) {
    const full = path.join(dir, entry);
    const st = statSync(full);
    if (st.isDirectory()) out.push(...listSourceFiles(full));
    else if (/\.(ts|tsx)$/.test(entry)) out.push(full);
  }
  return out;
}

/**
 * Composite a foreground HSL over a background HSL at `alpha` and return the WCAG
 * contrast ratio of the composited color against that background. Alpha-aware analogue
 * of `contrastRatio` — the actual ratio a `/NN` opacity variant renders.
 */
export function contrastRatioWithAlpha(fgHsl, bgHsl, alpha) {
  const fg = hslToRgb(fgHsl);
  const bg = hslToRgb(bgHsl);
  const composited = fg.map((c, i) => c * alpha + bg[i] * (1 - alpha));
  const lc = relativeLuminance(composited);
  const lb = relativeLuminance(bg);
  const [hi, lo] = lc >= lb ? [lc, lb] : [lb, lc];
  return (hi + 0.05) / (lo + 0.05);
}

/**
 * Evaluate every DECLARED opacity-variant pair at the alphas actually used in source,
 * in BOTH scopes, and assert each used `text-<token>/NN` is covered by a declared pair.
 * @param {{root:object, dark:object}} scopes
 * @param {{utility:string, fg:string, alpha:number}[]} usages  from scanOpacityVariants
 * @returns {{results:Array, failures:Array, uncovered:Array}}
 */
export function evaluateOpacityVariants(scopes, usages) {
  const results = [];
  const uncovered = [];
  for (const use of usages) {
    const pair = OPACITY_VARIANT_PAIRS.find((p) => p.utility === use.utility);
    if (!pair) {
      // a token opacity variant used in source with no modeled background to check it
      // against — fail closed (this is the exact hole a sub-floor variant hides in):
      // model it or drop it.
      uncovered.push(use);
      continue;
    }
    for (const scopeName of ["root", "dark"]) {
      const fg = scopes[scopeName][pair.fg];
      const bg = scopes[scopeName][pair.bg];
      if (!fg || !bg) {
        results.push({
          scope: scopeName,
          name: `${use.utility}/${Math.round(use.alpha * 100)} on ${pair.bg}`,
          floor: pair.floor,
          ratio: 0,
          pass: false,
          unresolved: !fg ? pair.fg : pair.bg,
        });
        continue;
      }
      const ratio = contrastRatioWithAlpha(fg, bg, use.alpha);
      const pass = ratio + 1e-9 >= pair.floor;
      results.push({
        scope: scopeName,
        name: `${use.utility}/${Math.round(use.alpha * 100)} on ${pair.bg}`,
        floor: pair.floor,
        ratio,
        pass,
      });
    }
  }
  const failures = results.filter((r) => !r.pass);
  return { results, failures, uncovered };
}

/** Evaluates the pairs and the glass of every palette. */
export function lintContrastFloor(cssText) {
  const results = paletteNames(cssText).flatMap((palette) =>
    [...evaluatePairs(parseScopedTokens(cssText, palette)).results, ...evaluateGlass(cssText, palette).results].map((r) => ({ ...r, palette })),
  );
  return { results, failures: results.filter((r) => !r.pass) };
}

/**
 * Full opacity-variant lint over the real tree: parse index.css tokens, scan src for
 * `text-<token>/NN` color utilities, evaluate them. Returns {results, failures,
 * uncovered}. Pure-ish (reads the tree it is given via `sourceFiles`).
 * @param {string} cssText
 * @param {string[]} sourceFiles  absolute paths to scan
 */
export function lintOpacityVariants(cssText, sourceFiles) {
  const usages = new Map();
  for (const file of sourceFiles) {
    for (const u of scanOpacityVariants(readFileSync(file, "utf8"))) {
      usages.set(`${u.utility}/${Math.round(u.alpha * 100)}`, u);
    }
  }
  const lints = paletteNames(cssText).map((palette) => evaluateOpacityVariants(parseScopedTokens(cssText, palette), [...usages.values()]));
  return {
    results: lints.flatMap((l) => l.results),
    failures: lints.flatMap((l) => l.failures),
    uncovered: lints[0].uncovered,
  };
}

function main() {
  const css = readFileSync(INDEX_CSS, "utf8");
  for (const what of unsoundStatus(css, paletteNames(css), parseScopedTokens, hslToRgb)) {
    console.error(`[contrast-floor] FAIL ${what} (docs/design.md)`);
    process.exitCode = 1;
  }
  const { results, failures } = lintContrastFloor(css);
  for (const r of results) {
    const tag = r.pass ? "ok  " : "FAIL";
    if (r.unresolved) {
      console.log(
        `[contrast-floor] ${tag} ${(r.palette ?? "").padEnd(6)} ${r.scope.padEnd(4)} ${r.name} — modeled token ${r.unresolved} missing in this scope (fail-closed)`,
      );
    } else {
      console.log(
        `[contrast-floor] ${tag} ${(r.palette ?? "").padEnd(6)} ${r.scope.padEnd(4)} ${r.name} — ${r.ratio.toFixed(2)}:1 (floor ${r.floor}:1)`,
      );
    }
  }

  // Opacity-variant lint: the `text-<token>/NN` classes used across the migrated
  // src tree must also clear the floor at their rendered alpha (the opacity-variant
  // blind spot). SessionBay has no visual-baseline-manifest, so the scan covers the
  // whole src tree (the off-token burndown is complete post-G1). Test files are
  // EXCLUDED — they carry fixture strings (scanner probes, class-name assertions)
  // that are not rendered surfaces and would surface as false uncovered variants.
  const scanFiles = listSourceFiles(SRC_DIR).filter(
    (f) => !/\.test(-d)?\.(ts|tsx)$/.test(f),
  );
  const ov = lintOpacityVariants(css, scanFiles);
  for (const r of ov.results) {
    const tag = r.pass ? "ok  " : "FAIL";
    if (r.unresolved) {
      console.log(
        `[contrast-floor] ${tag} ${(r.palette ?? "").padEnd(6)} ${r.scope.padEnd(4)} ${r.name} — modeled token ${r.unresolved} missing in this scope (fail-closed)`,
      );
    } else {
      console.log(
        `[contrast-floor] ${tag} ${(r.palette ?? "").padEnd(6)} ${r.scope.padEnd(4)} ${r.name} — ${r.ratio.toFixed(2)}:1 (floor ${r.floor}:1)`,
      );
    }
  }
  for (const u of ov.uncovered) {
    console.error(
      `[contrast-floor] UNCOVERED opacity variant text-${u.fg.replace(/^--/, "")}/${Math.round(u.alpha * 100)} ` +
        `— no modeled background pair to check it against (model it in OPACITY_VARIANT_PAIRS or drop the variant).`,
    );
  }

  // Group-variant self-contrast scan: a `group-[.X]:text-X` class (X a fill
  // token) renders the fill as its own foreground — ~1:1, an invisible control.
  // evaluatePairs (token VALUE pairs) and the opacity-variant scanner both miss
  // this; this source scan is the only net for it. Runs over the same non-test
  // source set as the opacity-variant scan.
  const sc = evaluateGroupSelfContrast(scanFiles);
  for (const r of sc.failures) {
    console.error(
      `[contrast-floor] FAIL ${r.file} ${r.classText} — fill token used as its own foreground in the .${r.token} group ` +
        `(~1:1 self-contrast; use text-${r.token}-foreground).`,
    );
  }

  const totalFailures =
    failures.length + ov.failures.length + ov.uncovered.length + sc.failures.length;
  if (totalFailures > 0) {
    if (failures.length + ov.failures.length > 0) {
      console.error(
        `[contrast-floor] ${failures.length + ov.failures.length} pair(s)/variant(s) below the WCAG-AA floor. ` +
          `Fix the token VALUES in src/index.css OR the rendered class (use the AA foreground, not the fill).`,
      );
    }
    process.exit(1);
  }
  console.log(
    `[contrast-floor] all ${results.length} token pairs + ${ov.results.length} opacity variants clear the WCAG-AA floor ` +
      `(${sc.results.length} group self-contrast scan).`,
  );
}

if (process.argv[1] && process.argv[1].endsWith("contrast-floor-lint.mjs")) {
  main();
}
