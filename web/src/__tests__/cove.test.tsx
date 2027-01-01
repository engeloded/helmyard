import { readFileSync } from 'node:fs'
import { render } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { ServerStatus } from '../api/servers'
import type { Snapshot, Wait } from '../api/types'
import { Cove, CoveFoot } from '../components/Cove'
import { isAsked } from '../lib/isAsked'
import { MOORING_COUNT, moorings } from '../lib/moorings'

const css = readFileSync('src/index.css', 'utf8')

const PALETTES_WITH_A_SCENE = ['bay', 'fern', 'lagoon', 'lichen', 'iris']

it('says nothing to a screen reader and uses only tokens that every scene has by day and by night', () => {
  const { container } = render(<><Cove boats={3} running={1} /><CoveFoot /></>)
  expect(container.querySelector('[data-cove]')).toHaveAttribute('aria-hidden', 'true')
  expect(container.querySelector('[data-cove-foot]')).toHaveAttribute('aria-hidden', 'true')
  const used = new Set([...container.innerHTML.matchAll(/var\((--cove-[a-z-]+)\)/g)].map(([, name]) => name))
  expect(used.size).toBeGreaterThan(8)
  // Only a palette with a detail of its season has a colour for it, and elsewhere the detail is hidden.
  used.delete('--cove-detail')
  for (const palette of PALETTES_WITH_A_SCENE) {
    for (const rule of [`:root[data-palette='${palette}'] {`, `:root.dark[data-palette='${palette}'] {`]) {
      const tokens = css.split(rule)[1].split('}')[0]
      for (const name of used) expect(tokens).toContain(`${name}:`)
    }
  }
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
