import { readFileSync } from 'node:fs'
import { render } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { ServerStatus } from '../api/servers'
import type { Snapshot, Wait } from '../api/types'
import { Cove } from '../components/Cove'
import { isAsked } from '../lib/isAsked'
import { hslToRgb, parseScopedTokens } from '../../scripts/contrast-floor-lint.mjs'

const css = readFileSync('src/index.css', 'utf8')

it('says nothing to a screen reader and uses only tokens that Bay has by day and by night', () => {
  const { container } = render(<Cove />)
  expect(container.querySelector('[data-cove]')).toHaveAttribute('aria-hidden', 'true')
  const used = new Set([...container.innerHTML.matchAll(/var\((--cove-[a-z-]+)\)/g)].map(([, name]) => name))
  expect(used.size).toBeGreaterThan(8)
  for (const rule of [":root[data-palette='bay'] {", ":root.dark[data-palette='bay'] {"]) {
    const tokens = css.split(rule)[1].split('}')[0]
    for (const name of used) expect(tokens).toContain(`${name}:`)
  }
})

it('holds the text against the lightest and the darkest part of the scene', () => {
  for (const rule of [":root[data-palette='bay'] {", ":root.dark[data-palette='bay'] {"]) {
    const value = (name: string) => new RegExp(`${name}: ([^;]+);`).exec(css.split(rule)[1].split('}')[0])![1]
    expect(value('--leaf-1')).toBe(value('--cove-glow'))
    expect(value('--leaf-2')).toBe(value('--cove-near'))
  }
  // The glow is a token of the lint too.
  expect(hslToRgb(parseScopedTokens(css, 'bay').dark['--leaf-1']!)).toHaveLength(3)
})

it('lights the lamp for a question of a server that answers, and for no finished turn', () => {
  const ask = (wait: Partial<Wait>) => ({ needs_you: [{ key: 'a', ...wait }] }) as unknown as Snapshot
  expect(isAsked(null)).toBe(false)
  expect(isAsked(ask({ asks: 'message' } as Partial<Wait>))).toBe(false)
  expect(isAsked(ask({}))).toBe(true)
  expect(isAsked(ask({}), [{ key: '', state: 'offline' }] as unknown as ServerStatus[])).toBe(false)
})
