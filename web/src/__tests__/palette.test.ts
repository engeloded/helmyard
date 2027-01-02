import { readFileSync } from 'node:fs'
import { beforeEach, expect, it } from 'vitest'
import { terminalLook } from '../components/advanced/terminalTheme'
import { PALETTES, currentPalette, onPalette, recallPalette, setPalette } from '../lib/palette'

beforeEach(() => {
  window.localStorage.clear()
  delete document.documentElement.dataset.palette
  document.head.innerHTML = '<meta name="theme-color" content="">'
})

const bars = () => document.querySelector('meta[name="theme-color"]')!.getAttribute('content')

it('takes the palette of the daemon, colours the bars and remembers it for the next visit', () => {
  setPalette('iris')
  expect(document.documentElement.dataset.palette).toBe('iris')
  expect(bars()).toBe(PALETTES.iris.dark)
  delete document.documentElement.dataset.palette
  recallPalette()
  expect(currentPalette()).toBe('iris')
})

it('stays as it is for a name that it does not know', () => {
  for (const name of [undefined, null, '', 'green', 'toString']) setPalette(name)
  expect(currentPalette()).toBe('bay')
  expect(window.localStorage).toHaveLength(0)
})

it('keeps an explicitly selected Fern palette on reload', () => {
  setPalette('fern')
  delete document.documentElement.dataset.palette
  recallPalette()
  expect(currentPalette()).toBe('fern')
  expect(bars()).toBe(PALETTES.fern.dark)
})

it('tells whoever draws its own colours', () => {
  let told = 0
  const stop = onPalette(() => told++)
  setPalette('paper')
  stop()
  setPalette('graphite')
  expect(told).toBe(1)
})

it('gives each palette the terminal background of its tokens at night, without a tint if neutral, and white by day', () => {
  const css = readFileSync('src/index.css', 'utf8')
  for (const palette of Object.keys(PALETTES) as (keyof typeof PALETTES)[]) {
    const night = terminalLook(false, palette).theme.background!
    if (palette === 'paper' || palette === 'graphite') expect(night).toMatch(/^#([0-9a-f]{2})\1\1$/)
    expect(css.split(`:root${palette === 'bay' ? '' : '.dark'}[data-palette='${palette}'] {`)[1].split('}')[0]).toContain(`--terminal-night: ${night};`)
    expect(terminalLook(true, palette).theme.background).toBe('#ffffff')
  }
  expect(terminalLook(false, 'fern').theme.background).toBe(PALETTES.fern.dark)
})
