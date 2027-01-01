/** The palettes of theme.palette in the configuration, each with its background by night and by day.
 *  The browser's own bars take that colour, and they cannot read the tokens of index.css. */
export const PALETTES = {
  bay: { dark: '#10192d', light: '#dee8f2' },
  fern: { dark: '#07130b', light: '#e2f3e8' },
  lichen: { dark: '#0c1307', light: '#eaf3e2' },
  lagoon: { dark: '#071311', light: '#e2f3f1' },
  iris: { dark: '#0b0713', light: '#e8e2f3' },
  paper: { dark: '#0a0a0a', light: '#ffffff' },
  graphite: { dark: '#121212', light: '#f0f0f0' },
} as const

export type Palette = keyof typeof PALETTES

export const DEFAULT_PALETTE: Palette = 'bay'

const STORAGE_KEY = 'sessionbay-palette'
const isPalette = (name: unknown): name is Palette => typeof name === 'string' && Object.hasOwn(PALETTES, name)

const listeners = new Set<() => void>()

/** For what draws its own colours and cannot read the tokens, such as a terminal. */
export function onPalette(listener: () => void) {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

/** The palette of the page now. */
export function currentPalette(): Palette {
  const name = document.documentElement.dataset.palette
  return isPalette(name) ? name : DEFAULT_PALETTE
}

/** The browser's bars take the background of the page. */
export function paintBrowserBars() {
  const mode = document.documentElement.classList.contains('light') ? 'light' : 'dark'
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', PALETTES[currentPalette()][mode])
}

/** Gives the page the palette that the daemon names. It is remembered, because only a browser that
 *  is logged in is told, and the next visit should start in it. */
export function setPalette(name: unknown) {
  if (!isPalette(name)) return
  document.documentElement.dataset.palette = name
  window.localStorage.setItem(STORAGE_KEY, name)
  paintBrowserBars()
  listeners.forEach((listener) => listener())
}

export const recallPalette = () => setPalette(window.localStorage.getItem(STORAGE_KEY))
