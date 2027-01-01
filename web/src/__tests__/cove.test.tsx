import { readFileSync } from 'node:fs'
import { act, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { ServerStatus } from '../api/servers'
import type { Snapshot, Wait } from '../api/types'
import { Cove } from '../components/Cove'
import { BayShore } from '../components/scene/BayShore'
import { NavArt } from '../components/scene/NavArt'
import { isAsked } from '../lib/isAsked'
import { MOORING_COUNT, moorings } from '../lib/moorings'
import { PALETTES, setPalette, type Palette } from '../lib/palette'
import { PaletteThumbs } from '../components/settings/PaletteThumbs'
import { wordOf } from '../lib/config/words'

const css = readFileSync('src/index.css', 'utf8')

const PALETTES_WITH_A_SCENE = ['bay', 'fern', 'lagoon', 'lichen', 'iris'] as const

const tokensOf = (palette: string, mode: '' | '.dark') => css.split(`:root${mode}[data-palette='${palette}'] {`)[1].split('}')[0]

const paint = (name: Palette) => act(() => setPalette(name))

afterEach(() => {
  paint('bay')
  delete document.documentElement.dataset.palette
  window.localStorage.clear()
})

it('says nothing to a screen reader', () => {
  const { container } = render(<><Cove boats={3} running={1} /><NavArt lit={false} /><BayShore /></>)
  for (const part of ['cove', 'nav-art', 'bay']) expect(container.querySelector(`[data-${part}]`)).toHaveAttribute('aria-hidden', 'true')
})

it.each(PALETTES_WITH_A_SCENE)('draws %s with colours that it has by day and by night, and ids of their own', async (palette) => {
  paint(palette)
  const { container } = render(<><Cove boats={8} running={3} /><NavArt lit /><BayShore /></>)
  if (palette !== 'bay') await waitFor(() => expect(container.querySelector(`[data-season="${palette}"]`)).not.toBeNull())
  const html = container.innerHTML
  const used = (prefix: string) => new Set([...html.matchAll(new RegExp(`var\\((--${prefix}-[a-z0-9-]+)\\)`, 'g'))].map(([, name]) => name))
  expect(used('cove').size).toBeGreaterThan(8)
  const art = palette === 'bay' ? '' : readFileSync(`src/components/scene/seasons/${palette}.css`, 'utf8')
  for (const mode of ['', '.dark'] as const) {
    for (const name of used('cove')) expect(tokensOf(palette, mode)).toContain(`${name}:`)
    // A colour of one mode only, as fireflies have, is of a part that the other mode does not show.
    for (const name of used('art')) expect(art, name).toContain(`${name}:`)
  }
  const ids = [...container.querySelectorAll('[id]')].map((el) => el.id)
  expect(new Set(ids).size).toBe(ids.length)
  for (const [, id] of html.matchAll(/url\(#([^)"&]+)/g)) expect(ids).toContain(id)
})

it('keeps amber for the lamp and what needs the user: no scene has it otherwise', () => {
  const { container } = render(<><NavArt lit={false} /><BayShore /></>)
  expect(container.querySelector('[data-nav-art]')).not.toHaveAttribute('data-lit')
  expect(container.querySelector('[data-bay]')!.innerHTML).not.toContain('--signal')
})

it.each(['paper', 'graphite'] as const)('draws nothing for %s', (palette) => {
  paint(palette)
  const { container } = render(<><Cove boats={3} running={1} /><NavArt lit /><BayShore /></>)
  expect(container).toBeEmptyDOMElement()
})

it('moors the boats it is told of, with a light on each that runs', () => {
  const { container, rerender } = render(<Cove boats={0} running={0} />)
  expect(container.querySelectorAll('[data-boat]')).toHaveLength(0)
  rerender(<Cove boats={5} running={2} />)
  expect(container.querySelectorAll('[data-boat]')).toHaveLength(5)
  expect(container.querySelectorAll('[data-boat-light]')).toHaveLength(2)
})

it('counts one boat for each open session of a server that answers, and no more than there are moorings', () => {
  const session = (id: string, more: object = {}) => ({ id, state: 'live', activity: 'idle', ...more })
  const of = (sessions: object[]) => ({ sessions, needs_you: [], groups: [] }) as unknown as Snapshot
  expect(moorings(null)).toEqual({ boats: 0, running: 0 })
  expect(moorings(of([session('a', { activity: 'working' }), session('b'), session('c', { agent_exited: true })]))).toEqual({ boats: 2, running: 1 })
  expect(moorings(of(Array.from({ length: 11 }, (_, i) => session(`s${i}`, { activity: 'working' }))))).toEqual({ boats: MOORING_COUNT, running: MOORING_COUNT })
})

it('lights the lamp for a question of a server that answers, and for no finished turn', () => {
  const ask = (wait: Partial<Wait>) => ({ needs_you: [{ key: 'a', ...wait }] }) as unknown as Snapshot
  expect(isAsked(null)).toBe(false)
  expect(isAsked(ask({ asks: 'message' } as Partial<Wait>))).toBe(false)
  expect(isAsked(ask({}))).toBe(true)
  expect(isAsked(ask({}), [{ key: '', state: 'offline' }] as unknown as ServerStatus[])).toBe(false)
})

it('names each theme in Settings with its season, or as plain, and keeps the saved name', () => {
  expect(Object.keys(PALETTES).map((name) => wordOf(name, 'theme.palette'))).toEqual(
    ['Bay, dusk', 'Fern, spring', 'Lichen, autumn', 'Lagoon, summer', 'Iris, winter', 'Paper, plain', 'Graphite, plain'],
  )
  const onPick = vi.fn()
  const { container } = render(<PaletteThumbs choices={Object.keys(PALETTES)} chosen="fern" onPick={onPick} />)
  expect(container.querySelector('[data-palette-thumbs]')).toHaveAttribute('aria-hidden', 'true')
  fireEvent.click(container.querySelector('[data-thumb="iris"]')!)
  expect(onPick).toHaveBeenCalledWith('iris')
})
