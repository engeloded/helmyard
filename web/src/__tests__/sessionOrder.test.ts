import { describe, expect, it } from 'vitest'
import type { Asks } from '../api/types'
import type { ListedSession } from '../hooks/useSessionSource'
import { arrange, countOf, hiddenWaits, inOrder, isDimmed, keepOrder, marksOf, marksText, sectionOf, waitCount, waitsOn } from '../lib/sessionOrder'
import { make, waitOf } from './homeWorld'

// Where the list puts each session: a group stays together, in the section of its most urgent member.

const at = (minute: number) => new Date(Date.UTC(2026, 5, 27, 12) + minute * 60_000).toISOString()

interface More {
  asks?: Asks
  since?: number
  /** Its group, "" for none. */
  group?: string
  kind?: 'ticket' | 'parent_session'
  helperOf?: string
  server?: string
  stale?: boolean
  active?: number
  extra?: Partial<ListedSession['session']>
}
const listed = (ref: string, started: number, { asks, since = 0, group = '', kind = 'ticket', helperOf, server = '', stale, active, extra }: More = {}): ListedSession => ({
  ref, server, stale, helperOf,
  session: { ...make({ id: ref, name: ref, created_at: at(started) }), ...(active !== undefined && { last_activity: at(active) }), ...extra },
  group: group ? { key: server ? `${server}~${group}` : group, title: group, kind } : undefined,
  wait: asks && waitOf({ ledger_id: ref, asks, since: at(since) }),
})
const working = { activity: 'working' } as const
const quiet = { activity: 'idle' } as const
const NOW = Date.parse(at(60))
const sections = (sessions: ListedSession[]) => arrange({ sessions, outside: [] }, NOW)
/** Each section with its blocks: a session alone as its ref, a group as the list of its refs. */
const shape = (sessions: ListedSession[]) =>
  sections(sessions).map(({ title, blocks }) => [title, ...blocks.map(({ group, items }) => (group ? items.map(({ ref }) => ref) : items[0].ref))])

describe('the section of a session', () => {
  it.each<[string, More, string]>([
    ['asks', { asks: 'question' }, 'needs you'],
    ['asks for a plan', { asks: 'plan' }, 'needs you'],
    ['has finished', { asks: 'message' }, 'finished'],
    ['runs', { extra: working }, 'live'],
    ['starts', { extra: { state: 'pending' } }, 'live'],
    ['stops', { extra: { state: 'stopping' } }, 'live'],
    ['rests', { extra: quiet }, 'idle'],
    ['is open', {}, 'idle'],
    ['is paused', { extra: { ...working, paused: { since: at(1) } } }, 'idle'],
    ['ended with a terminal', { asks: 'message', extra: { agent_exited: true } }, 'idle'],
    ['is out of reach', { asks: 'question', stale: true }, 'away'],
  ])('one that %s', (_, more, section) => expect(sectionOf(listed('a', 1, more))).toBe(section))

  it('lists the sections by urgency, and leaves out one that ended without a terminal', () => {
    const list = [
      listed('away', 1, { stale: true }), listed('idle', 2, { extra: quiet }), listed('live', 3, { extra: working }),
      listed('done', 4, { asks: 'message' }), listed('asks', 5, { asks: 'question' }), listed('dead', 6, { asks: 'question', extra: { state: 'dead' } }),
    ]
    expect(shape(list)).toEqual([['Needs you', 'asks'], ['Finished', 'done'], ['Live', 'live'], ['Idle', 'idle'], ['Out of reach', 'away']])
  })
})

describe('a group', () => {
  const ticket = (states: More[]) => states.map((more, i) => listed(`s${i}`, i, { group: 'g', ...more }))

  it.each<[More, More, string]>([
    [{ asks: 'question' }, { asks: 'message' }, 'Needs you'],
    [{ asks: 'message' }, { extra: working }, 'Finished'],
    [{ extra: working }, { extra: quiet }, 'Live'],
    [{ extra: quiet }, {}, 'Idle'],
    [{ extra: quiet }, { stale: true }, 'Idle'],
  ])('is in one place, that of its most urgent member: %o %o', (one, other, title) => {
    const got = sections(ticket([one, other]))
    expect(got.map((section) => section.title)).toEqual([title])
    expect(inOrder(got)).toHaveLength(2)
  })

  it('dims the members of another state, and counts only those of the section', () => {
    const [needs, live] = sections([...ticket([{ asks: 'question' }, { extra: working }, { extra: quiet }]), listed('alone', 9, { extra: working })])
    expect(needs.blocks[0].items.map((item) => isDimmed(item, needs.key))).toEqual(needs.blocks[0].items.map(({ ref }) => ref !== 's0'))
    expect(countOf(needs)).toBe(1)
    expect(countOf(live)).toBe(1)
    expect(live.title).toBe('Live')
  })

  it('is no group with one session alone, and one without a group is never in one', () => {
    const got = sections([listed('a', 1, { group: 'g' }), listed('b', 2), listed('c', 3, { helperOf: 'b' })])
    expect(got[0].blocks.map(({ group, items }) => [group, items.length])).toEqual([[undefined, 1], [undefined, 1], [undefined, 1]])
  })

  it('says what is inside, the most urgent first and without zeros', () => {
    const marks = marksOf(ticket([{ extra: working }, { asks: 'question' }, { extra: working }]))
    expect(marks).toEqual([{ section: 'needs you', count: 1 }, { section: 'live', count: 2 }])
    expect(marksText(marks)).toBe('1 needs you, 2 live')
    expect(marksText(marksOf(ticket([{ asks: 'question' }, { asks: 'plan' }, { asks: 'message' }, {}, { stale: true }])))).toBe('2 need you, 1 finished, 1 idle, 1 out of reach')
  })

  it('keeps groups of one name on two servers apart', () => {
    const list = ['x', 'x', 'y', 'y'].map((server, i) => listed(`s${i}`, i, { group: 'g', server }))
    expect(shape(list)).toEqual([['Idle', ['s3', 's2'], ['s1', 's0']]])
  })

  it('keeps a helper next to its lead, in the order of their start', () => {
    const list = [
      listed('lead', 1, { group: 'g', active: 5 }), listed('other', 2, { group: 'g', active: 20 }),
      listed('late', 4, { group: 'g', helperOf: 'lead', active: 2 }), listed('early', 3, { group: 'g', helperOf: 'lead', active: 40 }),
    ]
    expect(shape(list)).toEqual([['Idle', ['lead', 'early', 'late', 'other']]])
  })
})

describe('a group of a session and those it started', () => {
  const parent = (ref: string, started: number, more: More = {}) => listed(ref, started, { group: 'parent_session:lead', kind: 'parent_session', ...more })

  it('has its lead first, also where the lead rests and a helper of it asks', () => {
    const [needs] = sections([parent('lead', 1, { active: 1 }), parent('h1', 2, { helperOf: 'lead', asks: 'question', active: 50 }), parent('h2', 3, { helperOf: 'lead', extra: working })])
    expect(needs.title).toBe('Needs you')
    expect(needs.blocks[0].lead).toBe('lead')
    expect(needs.blocks[0].items.map(({ ref }) => ref)).toEqual(['lead', 'h1', 'h2'])
    expect(isDimmed(needs.blocks[0].items[0], needs.key)).toBe(true)
  })

  it('keeps its lead first when the agent of it ended and the helpers name nobody', () => {
    const [idle] = sections([parent('h', 2, { active: 50 }), parent('lead', 1, { extra: { agent_exited: true }, active: 1 })])
    expect(idle.blocks[0]).toMatchObject({ lead: 'lead', items: [{ ref: 'lead' }, { ref: 'h' }] })
  })

  it('has no lead once that has ended', () => {
    const [idle] = sections([parent('lead', 1, { extra: { state: 'dead' } }), parent('h1', 2), parent('h2', 3)])
    expect(idle.blocks[0].lead).toBeUndefined()
    expect(idle.blocks[0].group?.title).toBe('parent_session:lead')
  })

  it('finds the lead on another server by its key', () => {
    const list = ['lead', 'h'].map((id, i) => listed(`kf3x9a~${id}`, i, { server: 'kf3x9a', group: 'parent_session:lead', kind: 'parent_session' }))
    expect(sections(list)[0].blocks[0].lead).toBe('kf3x9a~lead')
  })
})

describe('the order', () => {
  it('has the longest wait first, a group by its longest waiting member', () => {
    const list = [
      listed('late', 1, { asks: 'question', since: 30 }),
      listed('a', 2, { group: 'g', asks: 'question', since: 40 }), listed('b', 3, { group: 'g', asks: 'dialog', since: 10 }),
      listed('middle', 4, { asks: 'plan', since: 20 }),
    ]
    expect(shape(list)).toEqual([['Needs you', ['b', 'a'], 'middle', 'late']])
  })

  it('counts only the waits of the section for a group', () => {
    const list = [listed('a', 1, { group: 'g', asks: 'question', since: 30 }), listed('b', 2, { group: 'g', asks: 'message', since: 1 }), listed('c', 3, { asks: 'question', since: 20 })]
    expect(shape(list)).toEqual([['Needs you', 'c', ['b', 'a']]])
  })

  it('mixes groups and single sessions by activity, the last active first', () => {
    const list = [
      listed('old', 1, { group: 'g', active: 10 }), listed('recent', 2, { group: 'g', active: 40 }),
      listed('newest', 3, { active: 50 }), listed('oldest', 4, { active: 30 }),
    ]
    expect(shape(list)).toEqual([['Idle', 'newest', ['recent', 'old'], 'oldest']])
  })

  it('takes the start of a session that has no activity yet', () => {
    expect(shape([listed('first', 1), listed('third', 30), listed('second', 2, { active: 20 })])).toEqual([['Idle', 'third', 'second', 'first']])
  })

  it('keeps those active in the last minute in the order of their start', () => {
    const list = [listed('later', 2, { active: 60 }), listed('earlier', 1, { active: 59.5 }), listed('quiet', 3, { active: 50 })]
    expect(shape(list)).toEqual([['Idle', 'earlier', 'later', 'quiet']])
  })

  it('has what waits outside the app after the others', () => {
    const asks = waitOf({ key: 'o', name: 'elsewhere', outside: true, since: at(3) })
    const done = waitOf({ key: 'p', asks: 'message', outside: true })
    const got = arrange({ sessions: [listed('a', 1, { asks: 'question', since: 5 })], outside: [{ server: '', wait: asks }, { server: '', wait: done }] })
    expect(got).toMatchObject([{ title: 'Needs you', outside: [{ wait: asks }] }, { title: 'Finished', blocks: [], outside: [{ wait: done }] }])
    expect(got.map(countOf)).toEqual([2, 1])
  })
})

describe('keepOrder', () => {
  it('holds the order of surviving sessions and removes terminated rows', () => {
    const before = sections([listed('a', 1), listed('b', 2), listed('gone', 3)])
    const kept = keepOrder(before, [listed('new', 0), listed('a', 1), listed('b', 2, { asks: 'question' })])
    expect(inOrder(kept).map((item) => item.ref)).toEqual(['b', 'a'])
    expect(inOrder(kept)[0].wait?.asks).toBe('question')
  })

  it('holds a group in its place and drops the lead that has gone', () => {
    const more = { group: 'parent_session:lead', kind: 'parent_session' } as const
    const list = [listed('lead', 1, { ...more, extra: working }), listed('h1', 2, more), listed('h2', 3, more)]
    const kept = keepOrder(sections(list), [list[1], list[2]])
    expect(kept.map(({ title }) => title)).toEqual(['Live'])
    expect(kept[0].blocks[0]).toMatchObject({ lead: undefined, items: [{ ref: 'h1' }, { ref: 'h2' }] })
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
