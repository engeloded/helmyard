import { readFileSync } from 'node:fs'
import { expect, it } from 'vitest'
import { hslToRgb, paletteNames, parseScopedTokens } from '../../scripts/contrast-floor-lint.mjs'

const css = readFileSync('src/index.css', 'utf8')
const regions = readFileSync('src/regions.css', 'utf8')

type Rgb = [number, number, number]

const hex = (value: string): Rgb => [1, 3, 5].map((i) => parseInt(value.slice(i, i + 2), 16)) as Rgb
const light = ([r, g, b]: Rgb) => {
  const [x, y, z] = [r, g, b].map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4))
  return 0.2126 * x + 0.7152 * y + 0.0722 * z
}
const ratio = (a: Rgb, b: Rgb) => (Math.max(light(a), light(b)) + 0.05) / (Math.min(light(a), light(b)) + 0.05)

const region = (palette: string, mode: 'light' | 'dark') => {
  const rule = `:root${mode === 'dark' ? '.dark' : ''}[data-palette='${palette}'] {`
  const block = regions.split(`\n${rule}`)[1].split('}')[0]
  return (name: string) => {
    const value = new RegExp(`--${name}: (#[0-9a-f]{6})`).exec(block)
    if (!value) throw new Error(`${palette} ${mode} has no --${name}`)
    return hex(value[1])
  }
}

/** Each text that lies on a region, with the region, and the least contrast between them. */
const PAIRS: [string, string, number][] = [
  // Names and what they did, down the sidebar; Settings on the glow at its foot.
  ...['side-1', 'side-2', 'side-3'].flatMap((side): [string, string, number][] => [['foreground', side, 7], ['muted-foreground', side, 4.5]]),
  ['foreground', 'side-4', 4.5],
  ['foreground', 'side-5', 4.5],
  ...['bar-1', 'bar-2', 'bar-3'].flatMap((bar): [string, string, number][] => [['foreground', bar, 7], ['muted-foreground', bar, 4.5]]),
  ['foreground', 'own', 7],
  ['muted-foreground', 'own', 4.5],
  ['foreground', 'code', 7],
  ['muted-foreground', 'code', 4.5],
]

const cases = paletteNames(css).flatMap((palette) => (['light', 'dark'] as const).map((mode) => [palette, mode] as const))

it.each(cases)('the text on the regions of %s keeps the floor, %s', (palette, mode) => {
  const tokens = parseScopedTokens(css, palette)[mode === 'light' ? 'root' : 'dark']
  const of = region(palette, mode)
  const failures = PAIRS.flatMap(([text, surface, floor]) => {
    const seen = ratio((hslToRgb(tokens[`--${text}`]) as Rgb).map((v) => v * 255) as Rgb, of(surface))
    return seen < floor ? [`${text} on ${surface}: ${seen.toFixed(2)} < ${floor}`] : []
  })
  const chip = ratio(of('tool-ink'), of('tool'))
  expect(chip < 7 ? [...failures, `tool chip: ${chip.toFixed(2)}`] : failures).toEqual([])
})
