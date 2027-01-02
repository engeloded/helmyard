import { readFileSync, readdirSync } from 'node:fs'
import { expect, it } from 'vitest'
import { colours, cssFile, jsonFile, terminalCss, terminalJson } from '../../scripts/term-theme.mjs'
import { searchColours, searchingLook, terminalLook } from '../components/advanced/terminalTheme'
import { PALETTES, type Palette } from '../lib/palette'

const ANSI = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'].flatMap((name) => [name, `bright${name[0].toUpperCase()}${name.slice(1)}`])
const EVERY = (Object.keys(PALETTES) as Palette[]).flatMap((palette) => (['light', 'dark'] as const).map((mode) => ({ palette, mode })))

const channels = (hex: string) => [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16) / 255)
const linear = (hex: string) => channels(hex).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
const luminance = (hex: string) => linear(hex).reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0)
const contrast = (a: string, b: string) => (Math.max(luminance(a), luminance(b)) + 0.05) / (Math.min(luminance(a), luminance(b)) + 0.05)
/** The hue in OKLab, in degrees. */
function hue(hex: string) {
  const [r, g, b] = linear(hex)
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  const a = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s
  const by = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s
  return ((Math.atan2(by, a) * 180) / Math.PI + 360) % 360
}

it('has the files of its generator (if not: npm run term-theme)', () => {
  expect(readFileSync(jsonFile, 'utf8')).toBe(terminalJson())
  expect(readFileSync(cssFile, 'utf8')).toBe(terminalCss())
})

it.each(EVERY)('is comfortable to read in $palette, $mode', ({ palette, mode }) => {
  const { theme, minimumContrastRatio } = terminalLook(mode === 'light', palette)
  const { band } = colours(palette, mode)
  expect(minimumContrastRatio).toBe(4.5)
  const grounds = { background: theme.background!, selection: theme.selectionBackground!, band }
  // Programs paint with this one. As text it is lifted by the ratio above.
  const paint = mode === 'dark' ? 'black' : 'white'
  expect(contrast(theme[paint]!, theme.background!)).toBeLessThan(1.6)
  expect(contrast(theme.foreground!, theme[paint]!)).toBeGreaterThanOrEqual(7)
  for (const name of ['foreground', ...ANSI.filter((each) => each !== paint)] as const) {
    const ink = theme[name as keyof typeof theme] as string
    expect(ink, name).toMatch(/^#[0-9a-f]{6}$/)
    for (const [ground, under] of Object.entries(grounds)) expect(contrast(ink, under), `${name} on ${ground}`).toBeGreaterThanOrEqual(4.5)
  }
  // The dark ground is not black, and a selection is seen on each ground.
  expect(theme.background).not.toBe('#000000')
  for (const ground of [theme.background!, band]) expect(contrast(theme.selectionBackground!, ground)).toBeGreaterThan(1.1)
  // Failed is red, passed is green, and blue is not cyan.
  expect(hue(theme.red!)).toBeLessThan(45)
  expect(Math.abs(hue(theme.green!) - 150)).toBeLessThan(15)
  expect(Math.abs(hue(theme.blue!) - hue(theme.cyan!))).toBeGreaterThan(18)
  // The text of the marked match and of a hit.
  const searching = searchingLook(mode === 'light', palette).theme
  expect(contrast(searching.selectionForeground!, searching.selectionBackground!)).toBeGreaterThanOrEqual(4.5)
  expect(contrast(theme.foreground!, searchColours(mode === 'light', palette).matchBackground)).toBeGreaterThanOrEqual(4.5)
})

it('has no light of a horizon in the plain palettes', () => {
  for (const { palette, mode } of EVERY) {
    const isPlain = palette === 'paper' || palette === 'graphite'
    expect(colours(palette, mode).horizon.includes('transparent')).toBe(isPlain)
  }
})

it('has no token that the page does not use', () => {
  const sources = readdirSync('src', { recursive: true, encoding: 'utf8' })
    .filter((name) => /\.(tsx?|css)$/.test(name) && name !== 'term.css' && !name.startsWith('__tests__'))
    .map((name) => readFileSync(`src/${name}`, 'utf8'))
    .join('\n')
  for (const token of new Set(terminalCss().match(/--term[a-z-]*(?=:)/g))) expect(sources).toContain(`var(${token})`)
})
