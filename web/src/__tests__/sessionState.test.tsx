import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { LiveSession, Snapshot, Wait } from '@/api/types'
import { StateDot, type DotTone } from '@/components/StateDot'
import { finishedOf, isQuestion, LOOKS, questionsOf, isAway, viewOf, waitFor, type SessionView } from '@/lib/sessionState'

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
    ['finished before running', { activity: 'working' }, finished, false, 'finished'],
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

describe('isAway', () => {
  const server = { key: 'kf3x9a', name: 'my-vm', address: 'my-vm', state: 'offline' as const }
  it('holds for the sessions of a server that does not answer, and for no others', () => {
    expect(isAway('kf3x9a~s1', [server])).toBe(true)
    expect(isAway('kf3x9a~s1', [{ ...server, state: 'online' }])).toBe(false)
    expect(isAway('s1', [server])).toBe(false)
    expect(isAway('kf3x9a~s1')).toBe(false)
  })
})
