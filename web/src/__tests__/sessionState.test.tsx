import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { LiveSession, Snapshot, Wait } from '@/api/types'
import { StateDot, type DotTone } from '@/components/StateDot'
import { finishedOf, isQuestion, LOOKS, questionsOf, shownOf, viewOf, waitFor, type SessionView } from '@/lib/sessionState'

const session = (change: Partial<LiveSession> = {}) => ({ id: 'a', harness: 'claude', state: 'running', agent_exited: false, ...change }) as LiveSession
const wait = (asks: Wait['asks'], id = 'a') => ({ key: `${id} ${asks}`, ledger_id: id, asks }) as Wait
const paused = { window: 'weekly' as const, since: '2030-01-01T00:00:00Z' }
const question = wait('question')
const finished = wait('message')

describe('viewOf', () => {
  it.each<[string, Partial<LiveSession>, Wait | undefined, boolean, SessionView]>([
    ['not reachable comes first', {}, question, true, 'away'],
    ['a question before an ended agent', { agent_exited: true }, question, false, 'needs_you'],
    ['a dialog before a pause', { paused }, wait('dialog'), false, 'needs_you'],
    ['a plan', {}, wait('plan'), false, 'needs_you'],
    ['dead', { state: 'dead' }, finished, false, 'ended'],
    ['an ended agent', { agent_exited: true }, finished, false, 'ended'],
    ['paused before finished', { paused }, finished, false, 'paused'],
    ['starting', { state: 'pending' }, finished, false, 'starting'],
    ['stopping', { state: 'stopping' }, undefined, false, 'stopping'],
    ['running', { activity: 'working' }, undefined, false, 'running'],
    ['idle', { activity: 'idle' }, undefined, false, 'idle'],
    ['a shell, or nobody knows', {}, undefined, false, 'open'],
    ['an older server with a finished turn', {}, finished, false, 'finished'],
    // Only a wait says that something waits: without one there is no card and nothing to answer.
    ['said to need you without a wait', { activity: 'needs_you' }, undefined, false, 'open'],
    ['said to be finished without a wait', { activity: 'finished' }, undefined, false, 'idle'],
  ])('%s', (_name, change, given, stale, view) => {
    expect(viewOf(session(change), given, stale)).toBe(view)
  })
})

describe('shownOf', () => {
  it('has a session that runs as running, whatever turn of it ended', () => {
    const both = (activity: LiveSession['activity'], ...waits: Wait[]) => ({ sessions: [session({ activity })], needs_you: waits }) as Snapshot
    const other = wait('message', 'b')
    expect(shownOf(both('working', finished, other))?.needs_you).toEqual([other])
    expect(shownOf(both('working', question))?.needs_you).toEqual([question])
    const idle = both('finished', finished)
    expect(shownOf(idle)).toBe(idle)
    expect(shownOf(null)).toBeNull()
  })
})

describe('the waits of a session', () => {
  const snapshot = { needs_you: [finished, question, wait('message', 'b')] } as Snapshot

  it('takes a question before a finished turn', () => {
    expect(waitFor(snapshot, 'a')).toBe(question)
    expect(waitFor({ needs_you: [question, finished] } as Snapshot, 'a')).toBe(question)
    expect(waitFor(snapshot, 'c')).toBeUndefined()
    expect(waitFor(null, 'a')).toBeUndefined()
  })

  it('counts questions and finished turns apart', () => {
    expect([...questionsOf(snapshot)]).toEqual(['a'])
    expect([...finishedOf(snapshot)]).toEqual(['b'])
    expect(isQuestion(finished)).toBe(false)
    expect(isQuestion(undefined)).toBe(false)
  })
})

it('gives each tone a shape of its own', () => {
  const tones: DotTone[] = ['live', 'waiting', 'finished', 'idle', 'quiet', 'ended', 'away']
  const shapes = tones.map((tone) => render(<StateDot tone={tone} label={tone} />).container.querySelector('[aria-hidden="true"]')!.className)
  expect(new Set(shapes).size).toBe(tones.length)
})

it('says every state in words', () => {
  expect(Object.values(LOOKS).map(({ label }) => label)).toEqual(['needs you', 'finished', 'running', 'idle', 'open', 'paused', 'starting', 'stopping', 'ended', 'not known'])
})
