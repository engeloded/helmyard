import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { StateDot } from '../components/StateDot'
import { LOOKS, type SessionView } from '../lib/sessionState'

// The table "States of a session" of docs/design.md. A change here is a change of that contract.

const TABLE: Record<SessionView, [badge: string, dot: string]> = {
  needs_you: ['warning', 'waiting'],
  running: ['running', 'live'],
  finished: ['news', 'finished'],
  idle: ['muted', 'idle'],
  open: ['muted', 'idle'],
  paused: ['muted', 'quiet'],
  starting: ['muted', 'quiet'],
  stopping: ['muted', 'quiet'],
  ended: ['muted', 'ended'],
  away: ['muted', 'away'],
}

describe('the looks of a session state', () => {
  it('are the table of the contract', () => {
    expect(Object.fromEntries(Object.entries(LOOKS).map(([view, look]) => [view, [look.badge, look.tone]]))).toEqual(TABLE)
  })

  it.each([
    ['waiting', 'rotate-45 bg-signal'],
    ['live', 'rounded-full bg-glow'],
    ['finished', 'rounded-[2px] bg-news'],
    ['idle', 'rounded-full border-2'],
    ['ended', 'h-[2px]'],
  ] as const)('draws %s in its shape', (tone, shape) => {
    const { container } = render(<StateDot tone={tone} label="state" />)
    expect(container.querySelector('[aria-hidden]')).toHaveClass(...shape.split(' '))
  })
})
