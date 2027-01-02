// No status box made by hand: outside components/ui, a banner, a callout or a chip that wears a status
// colour is an Alert or a Badge (docs/design.md). And how a session's state looks is said in one place,
// lib/sessionState.ts. Run by
// "npm run design-system:offtoken".
//
// A class list is read per JSX element, with the constants of the file that it names. A constant that no
// element names, such as a map of looks, is read by itself. It is a box when it
//   - draws an edge in a status colour, or
//   - lays a status tint (-soft, /NN or a var() of it) under something it gives padding.
// A solid fill (bg-success, bg-destructive) is no box: dots, meters and progress segments are those.
// Not boxes either, by what the element or one around it is:
//   - a control, which says what it does (button, a, Link, ...);
//   - a card that waits for the user (data-asks, data-urgent-card, data-waits);
//   - a row of a diff (data-line).
import { readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const STATUS = "(?:warning|destructive|success|news|telemetry|signal)";
const EDGE = new RegExp(`(?:^|\\s)(?:[\\w-]+:)*border(?:-[trblxy])?-(?:${STATUS}\\b|\\[[^\\]]*var\\(--${STATUS})|shadow-\\[[^\\]\\s]*var\\(--${STATUS}-border`);
const TINT = new RegExp(`(?:^|\\s)bg-(?:${STATUS}-soft\\b|${STATUS}/\\d|\\[[^\\]\\s]*var\\(--${STATUS})`);
const PADDING = /(?:^|\s)p[trblxy]?-/;

const CONTROLS = /^(button|a|input|select|textarea|Button|Link|\w*Trigger|\w*Item)$/;
const MARKED = new Set(["data-asks", "data-urgent-card", "data-waits", "data-line"]);

export const isStatusBox = (classes) => EDGE.test(classes) || (TINT.test(classes) && PADDING.test(classes));

const literals = (node, constants, used, out = []) => {
  if (ts.isStringLiteralLike(node) || ts.isTemplateHead(node) || ts.isTemplateMiddle(node) || ts.isTemplateTail(node)) out.push(node.text);
  else if (ts.isIdentifier(node) && constants.has(node.text)) {
    used.add(node.text);
    out.push(constants.get(node.text));
  }
  ts.forEachChild(node, (child) => void literals(child, constants, used, out));
  return out;
};

const isExempt = (element) => {
  for (let node = element; node; node = node.parent) {
    const open = ts.isJsxElement(node) ? node.openingElement : ts.isJsxSelfClosingElement(node) ? node : undefined;
    if (!open) continue;
    if (CONTROLS.test(open.tagName.getText())) return true;
    if (open.attributes.properties.some((a) => ts.isJsxAttribute(a) && MARKED.has(a.name.getText()))) return true;
  }
  return false;
};

/** What one file draws by hand: { line, classes }[] of status boxes, and of state looks. */
export function findInSource(file, source) {
  const tree = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const constants = new Map();
  const declarations = [];
  const walk = (node, visit) => {
    visit(node);
    ts.forEachChild(node, (child) => walk(child, visit));
  };
  walk(tree, (node) => {
    if (!ts.isVariableDeclaration(node) || !node.initializer || !ts.isIdentifier(node.name)) return;
    declarations.push(node);
    if (ts.isStringLiteralLike(node.initializer)) constants.set(node.name.text, node.initializer.text);
  });
  const used = new Set();
  const boxes = [];
  const looks = [];
  const line = (node) => tree.getLineAndCharacterOfPosition(node.getStart()).line + 1;
  walk(tree, (node) => {
    if (!ts.isJsxOpeningElement(node) && !ts.isJsxSelfClosingElement(node)) return;
    const tag = node.tagName.getText();
    for (const attribute of node.attributes.properties) {
      if (!ts.isJsxAttribute(attribute) || !attribute.initializer) continue;
      const name = attribute.name.getText();
      if (ts.isStringLiteral(attribute.initializer) && ((tag === "StateDot" && name === "tone") || (tag === "Badge" && name === "variant" && /^(news|running)$/.test(attribute.initializer.text)))) {
        looks.push({ line: line(attribute), classes: attribute.getText() });
      }
      if (name !== "className") continue;
      const classes = literals(attribute.initializer, constants, used).join(" ");
      if (isStatusBox(classes) && !isExempt(ts.isJsxOpeningElement(node) ? node.parent : node)) boxes.push({ line: line(node), classes });
    }
  });
  // What no element names: a map of looks, or a class list that another file takes.
  for (const node of declarations) {
    if (used.has(node.name.text)) continue;
    walk(node.initializer, (literal) => {
      if (!ts.isStringLiteralLike(literal) || !isStatusBox(literal.text)) return;
      for (let up = literal.parent; up && up !== node; up = up.parent) if (ts.isJsxAttribute(up)) return;
      boxes.push({ line: line(literal), classes: literal.text });
    });
  }
  return { boxes, looks };
}

const sources = (dir) =>
  readdirSync(dir).flatMap((entry) => {
    const full = path.join(dir, entry);
    if (statSync(full).isDirectory()) return entry === "__tests__" || entry === "ui" ? [] : sources(full);
    return /\.tsx?$/.test(entry) && !/\.test\.tsx?$/.test(entry) ? [full] : [];
  });

/** What moves to say that something is busy: nothing pulses (docs/design.md). A spinner is the one exception. */
export const PULSES = /\banimate-(pulse|ping|bounce)\b/;

/** Another face than the three of the app. font-[inherit] is none, and the terminal has the user's own. */
export const OTHER_FACE = /\bfont-serif\b|\bfont-\[(?:family-name:|['"_]*(?!inherit\b)[A-Za-z])|\bfontFamily\s*(?::|=\{?)\s*['"`]|\bfont-family:\s*(?!\s|['"]?(?:Geist|JetBrains Mono|Young Serif)\b|inherit\b)/;

/** A size that is not on the scale. Code has one of its own, 13px, and the display face has its titles: the face
 *  has to stand in the same list of classes. What is measured by the text around it (em) is none. Takes a line. */
export const offScale = (line) =>
  /\bstyle=.*\bfontSize\s*:\s*(?:[\d.]+\s*[,}]|['"`][\d.]+(?:px|rem|pt|vw|vh)\b)|\bfontSize=(?:\{\s*)?['"`]?[\d.]+(?:px|rem|pt)?['"`}]|\bfont-size:\s*(?:[\d.]+(?:px|rem|pt|vw|vh)|(?:clamp|min|max|calc)\()/.test(line) ||
  (line.match(/"[^"]*"|'[^']*'|`[^`]*`|[^"'`]+/g) ?? []).some((classes) =>
    (classes.match(/\btext-\[(?:length:)?(?:[\d.]+(?:px|rem|pt|vw|vh)|(?:clamp|min|max|calc)\([^\]]*)\]/g) ?? []).some(
      (size) => !(size === "text-[13px]" && /\bfont-mono\b/.test(classes)) && !(!/^text-\[(?:length:)?[\d.]+px/.test(size) && /\bfont-display\b/.test(classes)),
    ),
  );

const everywhere = (dir, wrong, files = /\.tsx?$/) =>
  readdirSync(dir).flatMap((entry) => {
    const full = path.join(dir, entry);
    if (statSync(full).isDirectory()) return entry === "__tests__" ? [] : everywhere(full, wrong, files);
    if (!files.test(entry)) return [];
    return readFileSync(full, "utf8").split("\n").flatMap((line, i) => (wrong.test(line) ? [{ file: full, line: i + 1 }] : []));
  });

/** Every hand-made box, look and pulse under src, as the messages the check prints. */
export function lintStatusBoxes(src) {
  const faces = everywhere(src, OTHER_FACE, /\.(tsx?|css)$/).map((hit) => `${path.relative(src, hit.file)}:${hit.line} takes another face: use font-sans, font-mono or font-display (docs/design.md)`);
  const moving = everywhere(src, PULSES).map((hit) => `${path.relative(src, hit.file)}:${hit.line} pulses: nothing moves but a small spinner while something is waited for (docs/design.md)`);
  const sizes = everywhere(src, { test: offScale }, /\.(tsx?|css)$/).map((hit) => `${path.relative(src, hit.file)}:${hit.line} has a text size of its own: use text-xs, text-sm or text-base, or font-mono text-[13px] for code (docs/design.md)`);
  return faces.concat(sizes, moving, sources(src).flatMap((file) => {
    const { boxes, looks } = findInSource(file, readFileSync(file, "utf8"));
    const at = (hit) => `${path.relative(src, file)}:${hit.line}`;
    return [
      ...boxes.map((hit) => `${at(hit)} makes a status box by hand: use Alert or Badge from components/ui (docs/design.md): ${hit.classes}`),
      ...looks.map((hit) => `${at(hit)} says the look of a state itself: take it from LOOKS in lib/sessionState.ts (docs/design.md): ${hit.classes}`),
    ];
  }));
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const found = lintStatusBoxes(fileURLToPath(new URL("../src", import.meta.url)));
  for (const message of found) console.error(`[status-box-lint] FAIL ${message}`);
  console.log(`[status-box-lint] ${found.length} found.`);
  if (found.length > 0) process.exitCode = 1;
}
