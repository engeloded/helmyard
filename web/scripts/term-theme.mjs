// npm run term-theme
// The colours of the terminal, for each palette by day and by night, from a few numbers per
// palette. They are written as #rrggbb, which is all that xterm's colours and marks can have in
// common: to src/components/advanced/terminalColors.json for xterm, and what the page draws
// around the terminal to src/term.css. Change the numbers here, never those files.

import { writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const here = (path) => fileURLToPath(new URL(path, import.meta.url))
export const jsonFile = here('../src/components/advanced/terminalColors.json')
export const cssFile = here('../src/term.css')

/** hue and chroma of the ground at night, the accent's hue by day and by night, and the horizon. */
const PALETTES = {
  bay: { hue: 255, chroma: 0.05, accent: { light: 165, dark: 235 }, horizon: [[0.72, 0.13, 20], [0.8, 0.11, 165]] },
  fern: { hue: 158, chroma: 0.035, accent: { light: 150, dark: 150 }, horizon: [[0.8, 0.1, 350], [0.8, 0.13, 150]] },
  lagoon: { hue: 215, chroma: 0.04, accent: { light: 190, dark: 200 }, horizon: [[0.83, 0.12, 75], [0.8, 0.12, 190]] },
  lichen: { hue: 100, chroma: 0.024, accent: { light: 115, dark: 118 }, horizon: [[0.7, 0.14, 45], [0.82, 0.11, 115]] },
  iris: { hue: 292, chroma: 0.058, accent: { light: 300, dark: 295 }, horizon: [[0.8, 0.09, 200], [0.74, 0.15, 310]] },
  paper: { hue: 0, chroma: 0, accent: { light: 150, dark: 150 } },
  graphite: { hue: 0, chroma: 0, accent: { light: 262, dark: 262 } },
}

/** Each hue leans a little to its palette's own; red, green and yellow less, to keep their meaning. */
const HUES = { red: 22, green: 150, yellow: 82, blue: 252, magenta: 335, cyan: 203 }
const pull = (hue, to, most) => hue + Math.max(-most, Math.min(most, ((to - hue + 540) % 360) - 180))

/** Lightness and chroma. */
const INK = {
  dark: { red: [0.79, 0.13], green: [0.83], yellow: [0.87], blue: [0.79], magenta: [0.81], cyan: [0.84] },
  light: { red: [0.47, 0.17], green: [0.46, 0.11], yellow: [0.48, 0.1], blue: [0.44, 0.15], magenta: [0.46, 0.15], cyan: [0.45, 0.08] },
}
/** How far the bright ones stand from the others: lighter at night, darker by day. */
const BRIGHTER = { dark: 0.05, light: -0.06 }

/** oklch as #rrggbb, each channel cut off where sRGB ends, as a browser does. */
export function oklch(lightness, chroma, hue) {
  const a = chroma * Math.cos((hue * Math.PI) / 180)
  const b = chroma * Math.sin((hue * Math.PI) / 180)
  const l = (lightness + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (lightness - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (lightness - 0.0894841775 * a - 1.291485548 * b) ** 3
  const linear = [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ]
  const byte = (value) => {
    const c = Math.max(0, Math.min(1, value))
    return Math.round(255 * (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055)).toString(16).padStart(2, '0')
  }
  return `#${linear.map(byte).join('')}`
}

/** All colours of one palette and mode. `band` is what stands behind a message of the user's in an
 *  agent's screen; the text is held against it too. */
export function colours(name, mode) {
  const { hue, chroma, accent, horizon } = PALETTES[name]
  const plain = chroma === 0
  const night = mode === 'dark'
  const tint = (value) => (plain ? 0 : value)
  const a = accent[mode]
  const inks = Object.fromEntries(
    Object.entries(HUES).flatMap(([colour, usual]) => {
      const turned = plain ? usual : pull(usual, hue, ['red', 'yellow', 'green'].includes(colour) ? 8 : 14)
      const [lightness, strength = plain ? 0.1 : 0.115] = INK[mode][colour]
      const bright = `bright${colour[0].toUpperCase()}${colour.slice(1)}`
      return [[colour, oklch(lightness, strength, turned)], [bright, oklch(lightness + BRIGHTER[mode], strength, turned)]]
    }),
  )
  // Never black at night.
  let background = oklch(plain ? (name === 'paper' ? 0.155 : 0.205) : 0.208, chroma, hue)
  if (!night) background = name === 'paper' ? '#ffffff' : oklch(0.988, tint(0.008), hue)
  const foreground = night ? oklch(0.93, tint(0.015), hue) : oklch(0.27, tint(0.035), hue)
  const dim = night ? oklch(0.76, tint(0.03), hue) : oklch(0.47, tint(0.035), hue)
  const cursor = night ? oklch(0.84, 0.13, a) : oklch(0.45, 0.14, a)
  const selection = night ? oklch(0.35, plain ? 0.03 : 0.075, a) : oklch(0.9, plain ? 0.028 : 0.06, a)
  const thumb = (step) => (night ? oklch(0.45 + step, tint(0.05), a) : oklch(0.78 - step, tint(0.05), a))
  // Amber, as all that wants a look.
  const amber = oklch(0.82, 0.15, 78)
  const theme = {
    background,
    foreground,
    cursor,
    cursorAccent: background,
    // With its alpha, for what reads it as #rrggbbaa.
    selectionBackground: `${selection}ff`,
    selectionInactiveBackground: `${selection}ff`,
    scrollbarSliderBackground: thumb(0),
    scrollbarSliderHoverBackground: thumb(0.08),
    scrollbarSliderActiveBackground: thumb(0.14),
    overviewRulerBorder: '#00000000',
    // Programs paint with black by night and white by day, so these are grounds near the terminal's own.
    // As text, xterm's minimumContrastRatio lifts them.
    black: night ? oklch(0.3, tint(0.03), hue) : oklch(0.22, tint(0.03), hue),
    brightBlack: dim,
    white: night ? oklch(0.87, tint(0.015), hue) : oklch(0.91, tint(0.018), hue),
    brightWhite: night ? oklch(0.97, tint(0.008), hue) : oklch(0.35, tint(0.035), hue),
    ...inks,
  }
  return {
    theme,
    search: {
      matchBackground: night ? oklch(0.4, 0.075, 75) : oklch(0.92, 0.085, 85),
      matchOverviewRuler: amber,
      activeMatchBackground: amber,
      activeMatchColorOverviewRuler: amber,
    },
    activeMatchForeground: oklch(0.22, 0.05, 70),
    edge: night ? oklch(0.32, tint(0.04), hue) : oklch(0.86, tint(0.025), hue),
    horizon: horizon ? horizon.map((stop) => oklch(...stop)) : ['transparent', 'transparent'],
    band: night ? oklch(0.275, chroma * 1.15, hue) : oklch(0.95, tint(0.02), hue),
  }
}

const everyMode = (name) => ({ light: colours(name, 'light'), dark: colours(name, 'dark') })

/** What xterm takes, by palette and mode. */
export function terminalJson() {
  const picked = ({ theme, search, activeMatchForeground }) => ({ theme, search, activeMatchForeground })
  return `${JSON.stringify(Object.fromEntries(Object.keys(PALETTES).map((name) => {
    const { light, dark } = everyMode(name)
    return [name, { light: picked(light), dark: picked(dark) }]
  })), null, 2)}\n`
}

/** What the page draws around the terminal, as design tokens. bay is also the page without a palette. */
export function terminalCss() {
  const rules = Object.keys(PALETTES).flatMap((name) => Object.entries(everyMode(name)).map(([mode, all]) => {
    const root = mode === 'dark' ? ':root.dark' : ':root'
    const selector = `${name === 'bay' ? `${root},\n` : ''}${root}[data-palette='${name}']`
    const tokens = {
      '--term': all.theme.background,
      '--term-fg': all.theme.foreground,
      '--term-cursor': all.theme.cursor,
      '--term-edge': all.edge,
      '--term-horizon-from': all.horizon[0],
      '--term-horizon-to': all.horizon[1],
    }
    return `${selector} {\n${Object.entries(tokens).map(([token, value]) => `    ${token}: ${value};\n`).join('')}}\n`
  }))
  return `/* Written by npm run term-theme (scripts/term-theme.mjs): change the colours there. */\n${rules.join('')}`
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  writeFileSync(jsonFile, terminalJson())
  writeFileSync(cssFile, terminalCss())
}
