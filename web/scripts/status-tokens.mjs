// What the status colours owe (docs/design.md): every palette says its own for day and night, the words and
// edges keep their contrast, and no two of one palette look alike. contrast-floor-lint.mjs holds every palette
// and mode to them.

export const STATUS_PAIRS = [
  { name: "warning-foreground on background (amber words)", fg: "--warning-foreground", bg: "--background", floor: 4.5 },
  { name: "warning-foreground on card", fg: "--warning-foreground", bg: "--card", floor: 4.5 },
  { name: "destructive-text on card", fg: "--destructive-text", bg: "--card", floor: 4.5 },
  { name: "telemetry on telemetry-soft (running badge)", fg: "--telemetry", bg: "--telemetry-soft", floor: 4.5 },
  { name: "success on card (added lines, connected)", fg: "--success", bg: "--card", floor: 4.5 },
  { name: "foreground on success-soft (added line)", fg: "--foreground", bg: "--success-soft", floor: 4.5 },
  { name: "muted-foreground on success-soft", fg: "--muted-foreground", bg: "--success-soft", floor: 4.5 },
  { name: "foreground on warning-soft (callout body)", fg: "--foreground", bg: "--warning-soft", floor: 4.5 },
  { name: "muted-foreground on warning-soft (callout aside)", fg: "--muted-foreground", bg: "--warning-soft", floor: 4.5 },
  { name: "warning-border on card (edge of an amber control)", fg: "--warning-border", bg: "--card", floor: 3.0 },
  { name: "warning-border on background", fg: "--warning-border", bg: "--background", floor: 3.0 },
  { name: "destructive-text on destructive-soft (error banner)", fg: "--destructive-text", bg: "--destructive-soft", floor: 4.5 },
  { name: "foreground on destructive-soft (error banner body)", fg: "--foreground", bg: "--destructive-soft", floor: 4.5 },
  { name: "muted-foreground on destructive-soft", fg: "--muted-foreground", bg: "--destructive-soft", floor: 4.5 },
];

/** What each palette says for itself, in its rule for the day and in its rule for the night. */
export const THEME_TOKENS = [
  "--telemetry", "--telemetry-soft", "--telemetry-border",
  "--success", "--success-soft", "--success-border",
  "--warning-soft", "--warning-border",
  "--destructive", "--destructive-text", "--destructive-soft", "--destructive-border",
];

/** What means the same in every palette: said once for the day and once for the night. */
export const SHARED_TOKENS = ["--signal", "--warning", "--warning-foreground", "--news", "--news-text", "--news-soft", "--news-border"];

const declares = (css, selector, token) => {
  const start = css.indexOf(`\n    ${selector} {`);
  return start >= 0 && new RegExp(`\\s${token}\\s*:`).test(css.slice(start, css.indexOf("\n    }", start)));
};

/** Every status token that a palette leaves unsaid: "palette mode token". */
export function missingStatusTokens(css, palettes) {
  const missing = (where, selector, tokens) => tokens.filter((token) => !declares(css, selector, token)).map((token) => `${where} ${token}`);
  return [
    ...missing("shared light", ":root", SHARED_TOKENS),
    ...missing("shared dark", ".dark", SHARED_TOKENS),
    ...palettes.flatMap((palette) => [
      ...missing(`${palette} light`, `:root[data-palette='${palette}']`, THEME_TOKENS),
      ...missing(`${palette} dark`, `:root.dark[data-palette='${palette}']`, THEME_TOKENS),
    ]),
  ];
}

// The words and the fills of the five states that a colour tells.
const SETS = [
  ["--telemetry", "--success", "--warning-foreground", "--destructive-text", "--news-text"],
  ["--telemetry", "--success", "--warning", "--destructive", "--news"],
];

// Where the palette's own colour is a green, what the agent does and what went well share it. The words on
// the badge tell them apart there.
const GREEN = ["fern light", "fern dark", "lagoon light", "lagoon dark", "lichen light", "lichen dark", "bay dark"];

/** The least distance in OKLab between two status colours; about 0.02 is the least that is seen at all. */
const APART = 0.04;

function oklab(rgb) {
  const [r, g, b] = rgb.map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s];
}

/**
 * The status colours of one palette and mode that look alike.
 * @param {Record<string, number[]>} tokens  as parseScopedTokens gives them
 * @param {string} where  "palette light" or "palette dark"
 * @param {(hsl: number[]) => number[]} toRgb
 */
export function alikeStatusColours(tokens, where, toRgb) {
  return SETS.flatMap((set) =>
    set.flatMap((a, i) =>
      set.slice(i + 1).flatMap((b) => {
        if (GREEN.includes(where) && a === "--telemetry" && b === "--success") return [];
        if (!tokens[a] || !tokens[b]) return [`${where}: ${tokens[a] ? b : a} is missing`];
        const [x, y] = [a, b].map((token) => oklab(toRgb(tokens[token])));
        const apart = Math.hypot(...x.map((v, n) => v - y[n]));
        return apart < APART ? [`${where}: ${a} and ${b} look alike (${apart.toFixed(3)})`] : [];
      }),
    ),
  );
}

/** Everything the tokens of the palettes lack: what is not declared, and what looks alike. */
export function unsoundStatus(css, palettes, tokensOf, toRgb) {
  return [
    ...missingStatusTokens(css, palettes).map((token) => `not declared: ${token}`),
    ...palettes.flatMap((palette) => {
      const { root, dark } = tokensOf(css, palette);
      return [...alikeStatusColours(root, `${palette} light`, toRgb), ...alikeStatusColours(dark, `${palette} dark`, toRgb)];
    }),
  ];
}
