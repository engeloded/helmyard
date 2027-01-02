import { beforeEach, expect, it } from 'vitest'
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
