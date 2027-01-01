import { describe, expect, it } from 'vitest'
import type { Asks } from '../api/types'
import type { ListedSession } from '../hooks/useSessionSource'
import { arrange, hiddenWaits, inOrder, keepOrder, waitCount, waitsOn } from '../lib/sessionOrder'
import { make, waitOf } from './homeWorld'

// The order beside a session: status first, then then activity within projects.

const at = (minute: number) => new Date(Date.UTC(2026, 5, 27, 12) + minute * 60_000).toISOString()

interface More {
  asks?: Asks
  since?: number
  group?: string
  helperOf?: string
  server?: string
  stale?: boolean
}
const listed = (ref: string, started: number, { asks, since = 0, group = 'g', helperOf, server = '', stale }: More = {}): ListedSession => ({
  ref, server, stale, helperOf, session: make({ id: ref, name: ref, created_at: at(started) }),
  group: { key: `${server} ${group}`, title: group }, wait: asks && waitOf({ ledger_id: ref, asks, since: at(since) }),
})
const shape = (sessions: ListedSession[]) =>
  arrange({ sessions, outside: [] }).map(({ title, blocks }) => [title, ...blocks.map(({ item, helpers }) => (helpers.length ? [item.ref, ...helpers.map((h) => h.ref)] : item.ref))])

describe('arrange', () => {
  it('orders by status across projects and separates uncertainty from activity', () => {
    const list = [
      listed('idle', 1, { group: 'old' }),
      listed('open', 2, { group: 'old' }),
      listed('paused', 3, { group: 'old' }),
      listed('starting', 4, { group: 'old' }),
      listed('stopping', 5, { group: 'new' }),
      listed('live', 6, { group: 'new' }),
      listed('finished', 7, { group: 'new', asks: 'message' }),
      listed('needs', 8, { group: 'new', asks: 'plan' }),
      listed('away', 9, { group: 'new', stale: true, asks: 'question' }),
      listed('exited', 10, { group: 'new' }),
      listed('dead', 11, { group: 'new', asks: 'question' }),
    ]
    const changes: Record<string, Partial<ListedSession['session']>> = {
      idle: { activity: 'idle' }, live: { activity: 'working' },
      paused: { activity: 'working', paused: { since: at(3) } },
      starting: { state: 'pending' }, stopping: { state: 'stopping' },
      away: { activity: 'working' }, exited: { agent_exited: true }, dead: { state: 'dead' },
    }
    expect(shape(list.map((item) => ({ ...item, session: { ...item.session, ...changes[item.ref] } })))).toEqual([
      ['Needs you', 'needs'], ['Finished', 'finished'], ['Live', 'live'], ['Paused', 'paused'], ['Idle', 'idle'],
      ['Starting or stopping', 'stopping', 'starting'], ['Open', 'open'], ['Out of reach', 'away'], ['Agent exited', 'exited'],
    ])
  })

  it('moves a helper to its own status and keeps same-status helpers with their lead', () => {
    const live = (ref: string, started: number, helperOf?: string): ListedSession => {
      const item = listed(ref, started, { helperOf })
      return { ...item, session: { ...item.session, activity: 'working' } }
    }
    expect(shape([live('lead', 1), live('working helper', 2, 'lead'), listed('quiet helper', 3, { helperOf: 'lead' })])).toEqual([
      ['Live', ['lead', 'working helper']], ['Open', 'quiet helper'],
    ])
  })

  it('puts blocked agents first and finished ones apart, the longest wait on top', () => {
    const list = [
      listed('done', 1, { asks: 'message', since: 1 }), listed('asks', 2, { asks: 'question', since: 9 }),
      listed('plan', 3, { asks: 'plan', since: 4 }), listed('may', 4, { asks: 'dialog', since: 6 }), listed('done too', 5, { asks: 'message', since: 0 }),
    ]
    expect(shape(list)).toEqual([['Needs you', 'plan', 'may', 'asks'], ['Finished', 'done too', 'done']])
  })

  const activeAt = (item: ListedSession, minute: number): ListedSession => ({ ...item, session: { ...item.session, last_activity: at(minute) } })
  const order = (sessions: ListedSession[], now: number) => inOrder(arrange({ sessions, outside: [] }, Date.parse(at(now)))).map(({ ref }) => ref)

  it('puts the project and the session with the newest activity first, and those alone in a group at the end', () => {
    const list = [
      activeAt(listed('old', 1, { group: 'new' }), 10), activeAt(listed('recent', 2, { group: 'new' }), 40),
      activeAt(listed('a', 3, { group: 'old' }), 30), activeAt(listed('b', 4, { group: 'old' }), 20),
      activeAt(listed('single', 5, { group: 'one' }), 50),
    ]
    expect(order(list, 60)).toEqual(['recent', 'old', 'a', 'b', 'single'])
  })

  it('takes the start of a session that has no activity yet', () => {
    const list = [listed('first', 1), listed('third', 30), activeAt(listed('second', 2), 20)]
    expect(order(list, 60)).toEqual(['third', 'second', 'first'])
  })

  it('keeps those active in the last minute in the order of their start', () => {
    const list = [activeAt(listed('later', 2), 60), activeAt(listed('earlier', 1), 59.5), activeAt(listed('quiet', 3), 50)]
    expect(order(list, 60)).toEqual(['earlier', 'later', 'quiet'])
  })

  it('moves a lead up with the activity of its helper, and keeps the helpers in their start order', () => {
    const list = [listed('lead', 1), activeAt(listed('h1', 2, { helperOf: 'lead' }), 5), activeAt(listed('h2', 3, { helperOf: 'lead' }), 40), activeAt(listed('other', 4), 20)]
    expect(order(list, 60)).toEqual(['lead', 'h1', 'h2', 'other'])
  })

  it('leaves the others of a group where they are while one of them waits', () => {
    expect(shape([listed('a', 1), listed('b', 2, { asks: 'question' }), listed('c', 3, { group: 'other' })])).toEqual([['Needs you', 'b'], ['Open', 'a', 'c']])
  })

  it('hangs helpers under their session, and takes out one that waits', () => {
    const list = [listed('lead', 1), listed('h1', 2, { helperOf: 'lead' }), listed('h2', 3, { helperOf: 'lead', asks: 'dialog' }), listed('h3', 4, { helperOf: 'h1' })]
    expect(shape(list)).toEqual([['Needs you', 'h2'], ['Open', ['lead', 'h1', 'h3']]])
  })

  it('keeps the helpers of a session that waits in their place', () => {
    const list = [listed('lead', 1, { asks: 'message' }), listed('other', 2), listed('h', 3, { helperOf: 'lead' })]
    expect(shape(list)).toEqual([['Finished', 'lead'], ['Open', 'h', 'other']])
  })

  it('takes a session whose server is away out of Needs you, since nobody knows', () => {
    expect(shape([listed('a', 1, { asks: 'question', stale: true })])).toEqual([['Out of reach', 'a']])
  })

  it('keeps groups of one name on two servers apart', () => {
    const list = [listed('a', 1, { server: 'x' }), listed('b', 4, { server: 'x' }), listed('c', 2, { server: 'y' }), listed('d', 3, { server: 'y' })]
    expect(shape(list)).toEqual([['Open', 'b', 'a', 'd', 'c']])
  })

  it('has what waits outside the app among the others', () => {
    const wait = waitOf({ key: 'o', name: 'elsewhere', outside: true, since: at(3) })
    const [needs] = arrange({ sessions: [listed('a', 1, { asks: 'question', since: 5 })], outside: [{ server: '', wait }] })
    expect(needs).toMatchObject({ title: 'Needs you', outside: [{ wait }] })
  })
})

describe('keepOrder', () => {
  it('holds the order of surviving sessions and removes terminated rows', () => {
    const before = arrange({ sessions: [listed('a', 1), listed('b', 2), listed('gone', 3)], outside: [] })
    const kept = keepOrder(before, [listed('new', 0), listed('a', 1), listed('b', 2, { asks: 'question' })])
    expect(inOrder(kept).map((item) => item.ref)).toEqual(['b', 'a'])
    expect(inOrder(kept)[0].wait?.asks).toBe('question')
  })
})

describe('what counts as waiting', () => {
  // The tiles, the way back to the list and both server filters count with these.
  it('is a question alone, and never a finished turn', () => {
    const source = {
      sessions: [listed('a', 1, { asks: 'question' }), listed('b', 2, { asks: 'message' }), listed('c', 3, { asks: 'message' })],
      outside: [{ server: 'x', wait: waitOf({ key: 'o', asks: 'message' }) }],
    }
    expect(waitCount(source)).toBe(1)
    expect(waitCount(source, 'a')).toBe(0)
    expect(waitsOn(source, 'x')).toBe(false)
    expect(waitsOn(source, '')).toBe(true)
  })
})

describe('hiddenWaits', () => {
  it('counts what waits on the servers that the filter hides', () => {
    const sessions = [listed('a', 1, { server: 'x', asks: 'question' }), listed('b', 2, { server: 'y', asks: 'dialog' }), listed('b2', 2, { server: 'y', asks: 'message' }), listed('b3', 2, { server: 'y', asks: 'message' }), listed('c', 3, { server: 'y', asks: 'question', stale: true }), listed('d', 4, { server: 'y' })]
    expect(hiddenWaits({ sessions, outside: [] }, 'x')).toEqual({ count: 1, servers: ['y'] })
    expect(hiddenWaits({ sessions, outside: [] }, null)).toEqual({ count: 0, servers: [] })
  })
})
