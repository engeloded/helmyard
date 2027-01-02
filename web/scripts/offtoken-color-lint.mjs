// Off-token color lint (G6) — SessionBay's own guard against TS/TSX rendered-code
// that bypasses the index.css token layer with a raw hex/rgb color or a Tailwind
// palette-literal class.
//
// Modeled on `frontend/eslint-rules/off-token-color.mjs` (same WHAT-to-flag: raw
// hex, `bg-/text-/border-/ring-/fill-/stroke-<palette>-<shade>` literals, plus bare
// `black`/`white` and raw `rgb()`/`rgba()` CSS function literals) and reuses ITS
// allowlist CONCEPT (a content-hash ratchet of pre-existing violations so the guard
// fails only on NEW ones) — but it is NOT a port. `frontend/` enforces this rule
// through an ESLint `Literal`/`TemplateElement`/`JSXText` AST visitor; this web app
// has NO ESLint toolchain at all (no `eslint` dependency, no config, no `lint`
// script), so standing one up just for this rule would be net-new tooling this
// guard is supposed to avoid. Instead this is a standalone Node CLI (matching the
// shape of `contrast-floor-lint.mjs`, the OTHER standalone guard already in this
// tree) that parses each source file with the TypeScript compiler API (already a
// project devDependency — no new dependency added either) and walks the resulting
// AST for string-literal-like nodes and JSX text. Using the real AST — not a
// source-text regex sweep — matters here: a plain regex over raw text would also
// match a `#`-prefixed short hex INSIDE A COMMENT (e.g. `// (#123 follow-up, G3)`,
// a real ticket-style reference in this tree, not a color), where the AST walk
// naturally skips comments because they are not literal/JSXText nodes.
//
// Ratchet: pre-existing violations are baselined by content-hash into
// `.design-system/offtoken-allowlist.json` (mirroring `frontend/.design-system/
// offtoken-allowlist.json`'s shape and $comment convention). This guard's hash
// diverges from the frontend recipe in TWO deliberate ways, both to make the
// identity LOCATION-BEARING rather than location-blind (`frontend/` keys only
// `sha256(relPath ␟ token)` and leans on a develop-diff ratchet on top; this app
// keeps only a superset check, so its per-violation identity has to carry enough
// location to be sound on its own):
//   1. a reflow-stable STRUCTURAL ANCHOR — the chain of enclosing named/structural
//      AST ancestors of the literal: declaration/function/class/member names,
//      object-property keys, the FULL enclosing JSX ELEMENT chain (each element's tag
//      PLUS its index among same-tag siblings under the same parent), attribute names,
//      and call callees (each with its same-callee sibling index). Every descriptor is
//      kind/name/same-key-sibling-count based — NEVER a line, a column, or a raw child
//      ordinal (see `anchorForNode` / `likeSiblingIndex`);
//   2. a per-ANCHOR occurrence index (the Nth identical token WITHIN that same anchor),
//      so several identical tokens in the SAME syntactic context are still distinct.
// So the hash is `sha256(relPath ␟ anchor ␟ token ␟ occurrenceInAnchor)`. This closes
// the location-blindness a bare per-file occurrence COUNT could not: with a plain count
// a same-file DELETE-here + RE-ADD-there of an already-waived repeated token (e.g. drop
// a waived `bg-white/5` from one element and add it to a NEW element in the same file)
// left the count — and every hash — unchanged, so a genuinely new off-token color
// passed silently. Anchoring on the syntactic context makes the re-added literal a
// DIFFERENT hash, because it lives under a different ancestor chain.
//
// Sibling disambiguation (the gate's finding). Two STRUCTURALLY-IDENTICAL siblings —
// e.g. two `<div className=…>` under one parent, or two `cn(…)` calls in one array —
// would collapse onto ONE anchor if the anchor were only a chain of kind/name tags,
// so relocating a waived token from one sibling to the other produced no new hash. The
// anchor therefore appends to each JSX-element and call descriptor its LIKE-SIBLING
// INDEX (`jsx:div#0` vs `jsx:div#1`) — the count of same-tag/same-callee siblings that
// precede it under the SAME parent (`likeSiblingIndex`). Because that count is taken
// over same-key positioned units only — whitespace `JsxText`, comments, and different-
// tag/different-callee siblings all carry a null key and are skipped — it is NOT a raw
// child ordinal and stays invariant to reformatting (which only adds/removes whitespace
// children) and to inserting unrelated markup. It changes only when the number of
// same-key siblings before the node changes: a genuine relocation to a different
// sibling slot, exactly the event that MUST re-hash. (A benign, safe-direction
// consequence: reordering two same-tag siblings that carry DIFFERENT off-token colors
// swaps their indices and re-flags both for a reviewable re-bless — never a silent
// pass.) The anchor stays reflow-stable in the sense that matters: it survives pure
// reformatting/whitespace edits, and changes on genuine content relocation between
// distinct source positions.
//
// The one remaining reflow-stable blind spot is now genuinely narrow and benign BY
// CONSTRUCTION: a delete+re-add of a waived token WITHIN the IDENTICAL site — the same
// enclosing declaration, the same enclosing element chain, the SAME same-tag sibling
// index, the same attribute name (or the same object-property key). That is not a
// relocation at all — it is the same waived usage put back in the same place, which by
// definition carries no new off-token color. A relocation to any different tag,
// attribute, declaration, object-key, call, wrapper element, OR a different same-tag
// sibling slot — the classes an attacker would use to smuggle in a NEW color — always
// changes the anchor and is caught.
// See `anchorForNode`, `likeSiblingIndex`, and `violationHash`.
// Two categories legitimately live in that baseline, both because the consuming
// API is a boundary that cannot read a CSS custom property, not because anyone
// forgot to migrate:
//   1. the xterm-canvas waiver — the `theme: {...}` objects `terminalTheme.ts` hands
//      to `new Terminal()` and the matching shell/selection colors are real hex/rgb
//      strings consumed by xterm.js's own canvas renderer;
//   2. the PWA/browser-manifest waiver — `pwaConfig.ts`'s manifest colors and the
//      matching `<meta name="theme-color">` in `index.html` are read by the OS/
//      browser chrome outside any stylesheet, so they must be literal hex too.
// Everything else the baseline captures (if anything) is genuine PRE-EXISTING
// debt this session did not introduce and is out of THIS feature's scope to
// migrate — the ratchet's job, exactly as in `frontend/`, is "no NEW off-token
// color", not "retroactively clean every literal in the tree". A NEW off-token color
// in ANY new syntactic context (a new declaration, element, attribute, object-key, a
// different same-tag sibling slot, or an additional occurrence within an existing
// context) fails the check; the sole reflow-stable blind spot — precise, not hidden —
// is a delete+re-add of an already-waived token WITHIN the IDENTICAL site (the same
// enclosing declaration + element chain + same-tag sibling index + attribute/key; see
// the anchor discussion above), where the re-add is by construction the same waived
// usage put back in the same place.
// Regenerating the allowlist to silence a genuine new violation is a deliberate,
// reviewable, `git diff`-visible act (`--write`), never automatic.
//
// SCOPE — what this guard does and does NOT cover (stated precisely so it does not
// overclaim an invariant it doesn't enforce): it walks `.ts`/`.tsx` files only (the
// CONSUMERS of the token layer), exactly like the sibling `contrast-floor-lint.mjs`
// source scan. It deliberately does NOT scan `src/index.css` — that file IS the token
// layer, the one place raw color values legitimately live (the `--token: <hsl>`
// declarations, plus a small amount of decorative chrome such as the `.dark body`
// ambient gradient). The token layer is guarded on its OWN terms by
// `contrast-floor-lint.mjs`, which parses index.css's token declarations and asserts
// the WCAG-AA floor; a raw literal sitting in a CSS rule body is a token-layer
// concern, not the consumer-bypass this ratchet owns, and — like any pre-existing
// literal — falls under the "no NEW off-token color, don't retroactively clean the
// tree" rule above. Closing the residual (scanning CSS rule bodies for raw color
// while exempting token declarations, which would in turn require tokenizing the
// decorative `.dark body` gradient) is a separate, larger design change, not this
// guard's remit.
//
// The detection core is exported PURE so it is unit-tested without touching disk.

import { readFileSync, readdirSync, statSync, writeFileSync, existsSync } from "node:fs";
import { createHash } from "node:crypto";
import { fileURLToPath } from "node:url";
import path from "node:path";
import ts from "typescript";

const WEB_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
export const SRC_DIR = path.join(WEB_ROOT, "src");
export const ALLOWLIST_PATH = path.join(WEB_ROOT, ".design-system", "offtoken-allowlist.json");

// Tailwind's default color palettes (the ones that carry a numeric shade scale).
// Semantic token classes (primary/foreground/border/success/warning/telemetry/…)
// are NOT in this list and are therefore never flagged — they ARE the token layer.
export const TAILWIND_PALETTES = Object.freeze([
  "slate", "gray", "zinc", "neutral", "stone",
  "red", "orange", "amber", "yellow", "lime", "green", "emerald", "teal",
  "cyan", "sky", "blue", "indigo", "violet", "purple", "fuchsia", "pink", "rose",
]);

// The color-bearing Tailwind utility prefixes this guard covers: fill states
// (bg), text, border/ring accents, and SVG fill/stroke (graph/chart surfaces).
const COLOR_UTILITY_PREFIXES = "bg|text|border|ring|fill|stroke|from|via|to|shadow|outline|decoration|divide|accent|caret";
const SHADES = "(?:50|100|200|300|400|500|600|700|800|900|950)";
const PALETTE_ALT = TAILWIND_PALETTES.join("|");

// A Tailwind palette literal: `bg-cyan-400`, `text-slate-200`, `fill-rose-300`,
// including an opacity suffix (`/30`).
const PALETTE_RE = new RegExp(
  `\\b(?:${COLOR_UTILITY_PREFIXES})-(?:${PALETTE_ALT})-${SHADES}(?:/[0-9]+)?\\b`,
  "g",
);

// A bare `black`/`white` color utility (no shade digits — Tailwind ships these two
// as their own un-numbered palette entries): `bg-black/80`, `border-white/10`.
const BLACK_WHITE_RE = new RegExp(
  `\\b(?:${COLOR_UTILITY_PREFIXES})-(?:black|white)(?:/[0-9]+)?\\b`,
  "g",
);

// A raw hex color, covering every valid CSS Color-4 hex length: #RGB (3), the
// #RGBA (4) short-form-with-alpha, #RRGGBB (6), and #RRGGBBAA (8). Each alternative
// is `\b`-terminated so we never match a PREFIX of a longer hex/id (e.g. `#1234`
// must NOT be matched inside `#12345`, and `#123` must NOT be matched inside a
// `#123x` word). The reference guard `frontend/eslint-rules/off-token-color.mjs`
// omits the 4-digit form (only 3/6/8); this guard deliberately supersets it to
// close that real coverage hole — a `color: '#f00a'` / `className="bg-[#1234]"`
// off-token literal is caught here where the reference would silently accept it.
// (The `\b` after each length means alternation order is immaterial: only the
// alternative whose run of hex digits ENDS at a word boundary can match, so a bare
// 4-digit `#f00a` matches ONLY the {4} branch, a 6-digit `#ff00aa` ONLY the {6}
// branch, etc.)
const HEX_RE = /#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})\b/g;

// A raw CSS color-function literal: `rgb(0, 255, 255)`, `rgba(0,0,0,0.5)`. Only
// matches when every component is a LITERAL number — `rgba(${var}, ${alpha})` (a
// template-literal interpolation) does not match this text-level pattern, which is
// correct: that shape carries no literal color at all in source text (the actual
// numbers come from a runtime expression, e.g. a resolved CSS token).
const RGB_FUNC_RE = /\brgba?\(\s*\d{1,3}\s*,\s*\d{1,3}\s*,\s*\d{1,3}\s*(?:,\s*[\d.]+\s*)?\)/g;

/**
 * Extract every off-token color token from a string of source text (already
 * isolated to a string-literal/JSX-text node's content — never raw file text with
 * comments still in it; see `collectLiteralTexts`).
 * @param {string} text
 * @returns {string[]} the matched offending tokens
 */
export function findOffTokenColors(text) {
  if (typeof text !== "string" || text.length === 0) return [];
  const out = [];
  for (const m of text.matchAll(PALETTE_RE)) out.push(m[0]);
  for (const m of text.matchAll(BLACK_WHITE_RE)) out.push(m[0]);
  for (const m of text.matchAll(HEX_RE)) out.push(m[0]);
  for (const m of text.matchAll(RGB_FUNC_RE)) out.push(m[0]);
  return out;
}

/**
 * Stable content-hash for one violation. Keyed to {relative path + structural anchor +
 * token + per-anchor occurrence index}, NEVER a line/column, so it survives a reflow
 * elsewhere in the file yet is DISTINCT for the same token in a different syntactic
 * location.
 *
 * Both the anchor and the occurrence index are DELIBERATELY part of the identity, and
 * this is where the guard improves on the `frontend/eslint-rules/off-token-color.mjs`
 * precedent rather than mirroring it. `frontend/`'s recipe is `sha256(relPath ␟ token)`
 * (no anchor, no occurrence) and leans on a separate develop-diff ratchet; this app
 * keeps only a superset check, so the per-violation identity must carry location on its
 * own or it is unsound. Two failure modes drive the two extra fields:
 *   - {path,token} ALONE collapses a repeated token to one hash, so a second, new
 *     occurrence of an already-waived token passes silently → the per-anchor OCCURRENCE
 *     index distinguishes repeats.
 *   - {path,token,per-FILE-count} is LOCATION-BLIND: a delete-here + re-add-there of a
 *     repeated token in the same file keeps the count (and hash set) identical, so a
 *     genuinely relocated literal in a NEW element/attribute/declaration/sibling-slot
 *     passes silently → the structural ANCHOR (see `anchorForNode`), which now includes
 *     the enclosing element chain WITH each element's same-tag sibling index, makes the
 *     relocated literal a different hash.
 *
 * Reflow-stability is preserved because NO field is positional in the line/column sense:
 * the anchor is a kind/name + same-key-sibling-COUNT chain (invariant to reformatting
 * and to inserting unrelated markup — whitespace/comment/different-tag siblings are
 * skipped) and the occurrence index is a COUNT within that anchor. The only reflow-stable
 * blind spot is a delete+re-add WITHIN the identical site (same declaration + same
 * element chain + same same-tag sibling index + same attribute/key) — the same waived
 * usage put back in the same place — which is benign by construction.
 * @param {string} relPath     path relative to WEB_ROOT (posix separators)
 * @param {string} anchor      the structural anchor of the literal (see anchorForNode)
 * @param {string} token       the offending token text
 * @param {number} occurrence  0-based index of this token WITHIN this {path, anchor}
 * @returns {string} 16-hex-char sha256 prefix
 */
export function violationHash(relPath, anchor, token, occurrence) {
  return createHash("sha256")
    // U+241F SYMBOL FOR UNIT SEPARATOR between fields
    .update(`${relPath}␟${anchor}␟${token}␟${occurrence}`)
    .digest("hex")
    .slice(0, 16);
}

/**
 * A stable, reflow-invariant STRUCTURAL ANCHOR for a literal node: the chain of
 * enclosing named/structural ancestors from the file root down to the node, each
 * rendered as `kind:name` (never a line/column and never a raw child ordinal). Only a
 * curated set of ancestors contribute a descriptor — the ones that give a literal a
 * meaningful "where am I" identity a human would recognize as its location:
 *   - a named binding: `var:<name>` / `fn:<name>` / `class:<name>` / `member:<name>`
 *   - an object-literal property: `key:<name>` (e.g. the xterm `theme: { background }`)
 *   - a JSX element + its same-tag sibling index, plus the attribute: `jsx:<tag>#<i>`
 *     and `attr:<name>` (e.g. `jsx:div#1` + `attr:className`). The descriptor is emitted
 *     at the POSITIONED element node (`JsxElement`/`JsxSelfClosingElement`/`JsxFragment`),
 *     NOT the opening tag, so (a) the FULL enclosing-element chain — every wrapper, not
 *     just the leaf — is part of the identity, and (b) two same-tag siblings are told
 *     apart by `#<i>` (see `likeSiblingIndex`).
 *   - a call + its same-callee sibling index: `call:<callee>#<i>` (e.g. the `cn(...)`
 *     class-merge helper).
 * Two literals in the SAME site share an anchor; a literal RELOCATED to a different
 * element / attribute / declaration / object-key / wrapper element / same-tag sibling
 * slot gets a different anchor. Because every descriptor is kind/name + a same-key
 * sibling COUNT (never a positional child ordinal), the anchor is invariant to
 * reformatting and to edits to unrelated code, while a genuine relocation always changes
 * at least one descriptor. Requires `setParentNodes` on the source file (set in `collectLiteralContexts`).
 * @param {import('typescript').Node} node
 * @returns {string} the anchor path (`>`-joined, root-first); `""` for a literal with
 *   no curated ancestor (e.g. a bare top-level expression).
 */
export function anchorForNode(node) {
  const parts = [];
  for (let n = node.parent; n; n = n.parent) {
    const d = anchorDescriptor(n);
    if (d) parts.push(d);
  }
  return parts.reverse().join(">");
}

/** The declared/identifier name of a node, when it exposes a plain `.text` name. */
function simpleName(name) {
  if (!name) return null;
  if (ts.isIdentifier(name) || ts.isStringLiteral(name) || ts.isNumericLiteral(name)) return name.text;
  if (ts.isPrivateIdentifier?.(name)) return name.text;
  return null;
}

/** The tag name of a JSX element as stable text (`div`, `Foo.Bar`). */
function jsxTagText(tagName) {
  if (ts.isIdentifier(tagName)) return tagName.text;
  if (ts.isPropertyAccessExpression(tagName)) {
    return `${jsxTagText(tagName.expression)}.${tagName.name.text}`;
  }
  return "jsx";
}

/**
 * The `jsx:<tag>` identity of a POSITIONED JSX unit — a node that sits directly in
 * a parent's children list (a `JsxElement`, a `JsxSelfClosingElement`, or a
 * `JsxFragment`). This is the granularity at which sibling `<div>…</div>` are truly
 * siblings: two adjacent elements are sibling `JsxElement`/`JsxSelfClosingElement`
 * nodes under one container, NOT sibling opening tags (a `JsxOpeningElement` is the
 * SOLE opening tag of its own `JsxElement`, so indexing at that node can never tell
 * two sibling elements apart). Returns `null` for any node that is not a positioned
 * JSX unit.
 * @param {import('typescript').Node} node
 * @returns {string | null}
 */
function jsxUnitKey(node) {
  if (ts.isJsxElement(node)) return `jsx:${jsxTagText(node.openingElement.tagName)}`;
  if (ts.isJsxSelfClosingElement(node)) return `jsx:${jsxTagText(node.tagName)}`;
  if (ts.isJsxFragment(node)) return "jsx:<>";
  return null;
}

/** The callee name of a call as stable text, when it is a plain identifier/member. */
function calleeText(expr) {
  if (ts.isIdentifier(expr)) return expr.text;
  if (ts.isPropertyAccessExpression(expr)) return `${calleeText(expr.expression)}.${expr.name.text}`;
  return "call";
}

/**
 * The `call:<callee>` identity of a `CallExpression` positioned unit (`cn(...)`), or
 * `null` for any other node. Two sibling `cn(...)` calls in one array/argument list
 * are the non-JSX analogue of two sibling `<div>` — the SAME repeatable-descriptor
 * collision — so they get the same disambiguation treatment.
 * @param {import('typescript').Node} node
 * @returns {string | null}
 */
function callUnitKey(node) {
  if (ts.isCallExpression(node)) return `call:${calleeText(node.expression)}`;
  return null;
}

/**
 * The stable "like-sibling" key of a node — the identity two DISTINGUISHABLE
 * positioned units would share, used to number same-identity siblings apart. It is
 * `jsx:<tag>` for a JSX unit, `call:<callee>` for a call, and `null` for everything
 * else (nodes that are not a repeatable positioned unit and therefore never need a
 * sibling index).
 * @param {import('typescript').Node} node
 * @returns {string | null}
 */
function likeSiblingKey(node) {
  return jsxUnitKey(node) ?? callUnitKey(node);
}

/**
 * The 0-based index of `node` among its LIKE-SIBLINGS: the children of its parent
 * that carry the identical `likeSiblingKey`. This is the field that disambiguates
 * two structurally-identical siblings (e.g. two `<div className=…>` under one
 * parent, or two `cn(…)` in one array) which would otherwise collapse onto a single
 * anchor and let a waived token be RELOCATED from one to the other without a new
 * hash (the gate's finding).
 *
 * It is deliberately NOT a raw child ordinal, and NOT reflow-unstable:
 *   - it counts ONLY same-key siblings — a whitespace-only `JsxText` node, a comment,
 *     a different-tag element, or any unrelated markup carries a `null` key and is
 *     skipped — so reformatting (which only adds/removes whitespace children) and
 *     inserting UNRELATED markup never shift it (this is precisely the property a raw
 *     `parent.getChildren()` ordinal LACKS in JSX, where whitespace becomes real
 *     `JsxText` children — the reflow-instability the iter-4→5 redesign removed);
 *   - it changes ONLY when the number of same-tag/same-callee siblings BEFORE `node`
 *     changes, i.e. a genuine relocation to a different sibling slot — exactly the
 *     event that must produce a new hash.
 * Iteration uses `ts.forEachChild` (AST children in source order — never token/trivia
 * nodes), so the count is over real positioned units only.
 * @param {import('typescript').Node} node  a positioned unit (JSX unit or call)
 * @returns {number}
 */
function likeSiblingIndex(node) {
  const container = node.parent;
  if (!container) return 0;
  const key = likeSiblingKey(node);
  if (key === null) return 0;
  let index = 0;
  let found = 0;
  ts.forEachChild(container, (child) => {
    if (likeSiblingKey(child) === key) {
      if (child === node) found = index;
      index += 1;
    }
  });
  return found;
}

/**
 * The single `kind:name` anchor descriptor an ancestor node contributes, or `null` if
 * it is a pass-through node (parentheses, fragments, expression wrappers, blocks) that
 * carries no location identity. Kept intentionally small and kind/name-based so it never
 * encodes a position.
 * @param {import('typescript').Node} n
 * @returns {string | null}
 */
function anchorDescriptor(n) {
  if (ts.isVariableDeclaration(n)) {
    const name = simpleName(n.name);
    return name ? `var:${name}` : null;
  }
  if (ts.isFunctionDeclaration(n)) return n.name ? `fn:${n.name.text}` : null;
  if (ts.isClassDeclaration(n)) return n.name ? `class:${n.name.text}` : null;
  if (
    ts.isMethodDeclaration(n) ||
    ts.isPropertyDeclaration(n) ||
    ts.isGetAccessorDeclaration(n) ||
    ts.isSetAccessorDeclaration(n)
  ) {
    const name = simpleName(n.name);
    return name ? `member:${name}` : null;
  }
  if (ts.isPropertyAssignment(n) || ts.isShorthandPropertyAssignment(n)) {
    const name = simpleName(n.name);
    return name ? `key:${name}` : null;
  }
  if (ts.isJsxAttribute(n)) {
    const name = ts.isIdentifier(n.name) ? n.name.text : simpleName(n.name);
    return name ? `attr:${name}` : "attr";
  }
  // JSX ELEMENT NESTING is captured at the POSITIONED-unit nodes (`JsxElement` /
  // `JsxSelfClosingElement` / `JsxFragment`) — NOT at `JsxOpeningElement`. An opening
  // tag is the sole opening of its own element, so it can never distinguish two
  // sibling elements; the element nodes themselves ARE the siblings under a shared
  // container. Emitting here (and NOT on the opening element) also means a wrapper
  // element `<section><div …/></section>` contributes its own `jsx:section#i` to the
  // descendant's anchor — the opening tag is a sibling-child of the element, not an
  // ancestor of its content, so wrapper tags were previously invisible; walking the
  // element nodes makes the full enclosing-element chain part of the identity. Each
  // carries its like-sibling index so two same-tag siblings are distinct.
  const jsxKey = jsxUnitKey(n);
  if (jsxKey !== null) return `${jsxKey}#${likeSiblingIndex(n)}`;
  if (ts.isCallExpression(n)) return `call:${calleeText(n.expression)}#${likeSiblingIndex(n)}`;
  return null;
}

/** Convert an absolute path to a posix path relative to root (stable across OSes). */
export function toRelPosix(root, abs) {
  let rel = abs;
  if (abs.startsWith(root)) rel = abs.slice(root.length);
  return rel.replace(/^[/\\]+/, "").replace(/\\/g, "/");
}

/**
 * Parse `source` with the TypeScript compiler and return every string-literal-like,
 * JSX-text, and template-literal-segment node's TEXT content — the exact surface a
 * rendered class name or a literal color string can appear in. Comments, identifiers,
 * and non-string tokens are never visited, so a `#123`-style ticket reference living
 * in a `//` comment (a real case in this tree — see `src/lib/sessionName.ts`) is
 * never mistaken for a hex color.
 *
 * `ts.isStringLiteralLike` covers plain string literals AND a substitution-free
 * template literal (`` `bg-cyan-400` ``, kind `NoSubstitutionTemplateLiteral`), but a
 * template literal WITH a `${…}` substitution is a DIFFERENT node shape — a
 * `TemplateExpression` whose static text lives in a leading `TemplateHead` plus a
 * `TemplateMiddle`/`TemplateTail` per span (e.g. `` `bg-red-500 ${x}` `` has head
 * text `"bg-red-500 "`). Those are ordinary child nodes reached by `forEachChild`, so
 * visiting them explicitly closes the gap: without it, `cn(\`bg-red-500 ${x}\`)`
 * collected zero literal texts and the palette literal in the head silently bypassed
 * the guard (WHAT-parity with `frontend/eslint-rules/off-token-color.mjs`, which
 * visits `TemplateElement` — this app's TS-compiler equivalent is Head/Middle/Tail).
 * @param {string} filePath  used only to pick the TSX vs TS scanner variant
 * @param {string} source
 * @returns {{ text: string, anchor: string }[]} each literal's TEXT plus its stable
 *   structural anchor (see `anchorForNode`), in AST-traversal (document) order.
 */
export function collectLiteralContexts(filePath, source) {
  const scriptKind = filePath.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const sourceFile = ts.createSourceFile(
    filePath,
    source,
    ts.ScriptTarget.Latest,
    /* setParentNodes */ true, // anchorForNode walks node.parent — REQUIRED
    scriptKind,
  );
  const contexts = [];
  const visit = (node) => {
    if (ts.isStringLiteralLike(node)) {
      contexts.push({ text: node.text, anchor: anchorForNode(node) });
    } else if (ts.isJsxText(node)) {
      contexts.push({ text: node.getText(sourceFile), anchor: anchorForNode(node) });
    } else if (ts.isTemplateHead(node) || ts.isTemplateMiddle(node) || ts.isTemplateTail(node)) {
      contexts.push({ text: node.text, anchor: anchorForNode(node) });
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return contexts;
}

/**
 * The TEXT of every string-literal-like / JSX-text / template-segment node, in
 * traversal order — a thin projection of `collectLiteralContexts` for callers (and
 * tests) that only need the literal contents, not their anchors.
 * @param {string} filePath
 * @param {string} source
 * @returns {string[]}
 */
export function collectLiteralTexts(filePath, source) {
  return collectLiteralContexts(filePath, source).map((c) => c.text);
}

/**
 * Every off-token violation in ONE file: {token, anchor, occurrence, hash}[]. Each
 * identical token in the SAME structural anchor gets a monotonically-increasing 0-based
 * `occurrence` index (AST-traversal order); the anchor plus that per-anchor index make
 * a repeated off-token color yield DISTINCT hashes AND make the same token in a
 * different location (a relocation) a DIFFERENT hash — so the ratchet checks every
 * individual occurrence in its own context, not just the first of each {path, token}
 * pair, and is not blind to a same-file delete-here/add-there relocation. See
 * `violationHash` / `anchorForNode` for why this stays reflow-stable.
 * @param {string} absPath
 * @param {string} relPath  relative to WEB_ROOT
 */
export function findFileViolations(absPath, relPath) {
  const source = readFileSync(absPath, "utf8");
  const out = [];
  const seenCount = new Map(); // `${anchor}␟${token}` -> times already seen in THIS {file, anchor}
  for (const { text, anchor } of collectLiteralContexts(absPath, source)) {
    for (const token of findOffTokenColors(text)) {
      const key = `${anchor}␟${token}`;
      const occurrence = seenCount.get(key) ?? 0;
      seenCount.set(key, occurrence + 1);
      out.push({ token, anchor, occurrence, hash: violationHash(relPath, anchor, token, occurrence) });
    }
  }
  return out;
}

/** Recursively list `*.ts`/`*.tsx` files under `dir`, excluding test files (same
 * convention `contrast-floor-lint.mjs` uses: test files carry fixture strings, not
 * rendered surfaces, and `.test-d.ts` files are type-only and emit no runtime
 * classes at all). */
export function listLintedFiles(dir) {
  const out = [];
  for (const entry of readdirSync(dir)) {
    const full = path.join(dir, entry);
    const st = statSync(full);
    if (st.isDirectory()) {
      out.push(...listLintedFiles(full));
    } else if (/\.(ts|tsx)$/.test(entry) && !/\.test(-d)?\.(ts|tsx)$/.test(entry)) {
      out.push(full);
    }
  }
  return out;
}

/**
 * Walk every linted file under `srcDir` and collect the de-duplicated, sorted set
 * of violation hashes the tree produces TODAY.
 * @param {string} srcDir
 * @param {string} root  paths are hashed relative to this root
 */
export function collectTreeViolations(srcDir, root) {
  const violations = [];
  for (const abs of listLintedFiles(srcDir)) {
    const rel = toRelPosix(root, abs);
    for (const v of findFileViolations(abs, rel)) {
      violations.push({ file: rel, ...v });
    }
  }
  return violations;
}

function parseAllowlist(text) {
  try {
    const json = JSON.parse(text);
    return new Set(json.hashes ?? []);
  } catch {
    return new Set();
  }
}

function loadAllowlist(allowlistPath) {
  if (!existsSync(allowlistPath)) return new Set();
  return parseAllowlist(readFileSync(allowlistPath, "utf8"));
}

/**
 * Superset-invariant classifier (PURE, unit-tested without touching disk): every
 * violation the tree produces today must already be in the committed allowlist, or
 * a NEW off-token color slipped past the guard (or the allowlist is stale).
 * Deliberately simpler than `frontend/`'s merge-base-relative ratchet (no `--bless`/
 * develop-diff machinery) — this app's violation surface is small and the two
 * legitimate waiver categories are structural (an external, non-token-capable API
 * boundary), not an evolving large population, so the superset check alone is a
 * sound, low-complexity guard for it.
 * @param {{currentHashes: Set<string>, allowlist: Set<string>}} args
 */
export function classifyOfftokenCheck({ currentHashes, allowlist }) {
  const missing = [...currentHashes].filter((h) => !allowlist.has(h)).sort();
  if (missing.length) {
    return {
      ok: false,
      missing,
      message:
        `${missing.length} off-token color violation(s) are not in the allowlist — ` +
        `a NEW off-token color was introduced, or the allowlist is stale. Replace the ` +
        `literal with a semantic token, OR (only for a genuinely non-token-capable ` +
        `boundary, e.g. a canvas/manifest API) re-baseline deliberately: ` +
        `node scripts/offtoken-color-lint.mjs --write`,
    };
  }
  return {
    ok: true,
    missing: [],
    message: `offtoken-color-lint OK (${currentHashes.size} current violation(s), all allowlisted).`,
  };
}

function main() {
  const write = process.argv.includes("--write");
  const violations = collectTreeViolations(SRC_DIR, WEB_ROOT);
  const currentHashes = new Set(violations.map((v) => v.hash));

  if (write) {
    const out = {
      $comment:
        "BASELINE RATCHET for offtoken-color-lint.mjs (G6). Content-hashes of " +
        "off-token color violations that are structural — a boundary (xterm.js canvas " +
        "renderer, the PWA manifest / theme-color meta) that cannot consume a CSS custom " +
        "property — plus any genuinely pre-existing debt out of this feature's scope. " +
        "Each hash = sha256(relPath ␟ anchor ␟ token ␟ occurrenceInAnchor)[:16], keyed to " +
        "{path + structural anchor (enclosing named binding / object-key / FULL JSX-element " +
        "chain with each element's same-tag sibling index / call-with-sibling-index) + token " +
        "+ per-anchor occurrence}, NEVER a line number, so it survives reflows yet still " +
        "distinguishes each occurrence AND catches a same-file relocation of a waived token " +
        "to a new element/attribute/declaration/wrapper/same-tag-sibling-slot. Regenerate ONLY to intentionally " +
        "re-baseline (a sanctioned migration, or a newly-justified structural waiver) — never " +
        "to silence a violation a contributor just introduced: node scripts/offtoken-color-lint.mjs --write",
      hashes: [...currentHashes].sort(),
    };
    writeFileSync(ALLOWLIST_PATH, JSON.stringify(out, null, 2) + "\n");
    console.log(`[offtoken-color-lint] wrote ${currentHashes.size} hash(es) -> ${path.relative(WEB_ROOT, ALLOWLIST_PATH)}`);
    return;
  }

  const allowlist = loadAllowlist(ALLOWLIST_PATH);
  for (const v of violations) {
    const tag = allowlist.has(v.hash) ? "waived" : "FAIL  ";
    console.log(`[offtoken-color-lint] ${tag} ${v.file} — ${v.token} (${v.hash})`);
  }
  const verdict = classifyOfftokenCheck({ currentHashes, allowlist });
  if (!verdict.ok) {
    console.error(`[offtoken-color-lint] ${verdict.message}`);
    for (const h of verdict.missing) {
      const v = violations.find((x) => x.hash === h);
      console.error(`  NEW: ${v?.file ?? "?"} — ${v?.token ?? h}`);
    }
    process.exit(1);
  }
  console.log(`[offtoken-color-lint] ${verdict.message}`);
}

if (process.argv[1] && process.argv[1].endsWith("offtoken-color-lint.mjs")) {
  main();
}
