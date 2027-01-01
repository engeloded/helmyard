import { describe, expect, it } from 'vitest'
import type { About, LiveSession, SessionMessage } from '../api/types'
import { adoptAbout, adoptBell, adoptHistory, adoptMessage, adoptSession, adoptSnapshot, mergeSnapshots, onlyServer, serverOf, serverPath, splitRef } from '../lib/serverRef'
import { groupOf, make, snapshotOf, waitOf } from './homeWorld'

const at = '2026-06-27T12:00:00Z'
const mail = { id: 'm', kind: 'message', to: 'a', from: 'p', state: 'waiting', says: 'x', created_at: at, expires_at: at } as SessionMessage

describe('the id of a session on another server', () => {
  it('is split in the server and the id there', () => {
    expect(splitRef('kf3x9a~4b1c')).toEqual({ server: 'kf3x9a', id: '4b1c' })
    expect(splitRef('4b1c-22')).toEqual({ server: '', id: '4b1c-22' })
    expect(serverOf(undefined)).toBe('')
  })

  it('names no server that could lead elsewhere', () => {
    for (const ref of ['../../x~1', 'KF3X9A~1', 'kf3x9~1', 'kf3x9a/~1', '~1']) expect(splitRef(ref)).toEqual({ server: '', id: ref })
  })

  it('gives the address of the API there', () => {
    expect(serverPath('', '/sessions')).toBe('/sessions')
    expect(serverPath('kf3x9a', '/sessions')).toBe('/servers/kf3x9a/api/sessions')
  })
})

describe('what another server says', () => {
  it('keeps every id with its server', () => {
    const live = { ...make({ id: 'a', parent_id: 'p', group_key: 'folder:/w' }), helper_of: 'p', mail: [mail] } as LiveSession
    const got = adoptSnapshot('kf3x9a', snapshotOf([live], {
      groups: [groupOf('folder:/w', ['a'])],
      needs_you: [waitOf({ key: 'w', ledger_id: 'a', group_key: 'folder:/w' }), waitOf({ key: 'o', outside: true })],
      progress: [{ session: 'a', group_key: 'folder:/w', updated_at: at }],
    }))
    expect(got.sessions[0]).toMatchObject({ id: 'kf3x9a~a', parent_id: 'kf3x9a~p', helper_of: 'kf3x9a~p', group_key: 'kf3x9a~folder:/w' })
    expect(got.sessions[0].mail![0]).toMatchObject({ id: 'kf3x9a~m', to: 'kf3x9a~a', from: 'kf3x9a~p' })
    expect(got.groups[0]).toMatchObject({ key: 'kf3x9a~folder:/w', session_ids: ['kf3x9a~a'] })
    expect(got.needs_you.map((w) => [w.key, w.ledger_id])).toEqual([['kf3x9a~w', 'kf3x9a~a'], ['kf3x9a~o', undefined]])
    expect(got.progress[0]).toMatchObject({ session: 'kf3x9a~a', group_key: 'kf3x9a~folder:/w' })
  })

  it('leaves what this server says as it is', () => {
    const session = make()
    expect(adoptSession('', session)).toBe(session)
    const snapshot = snapshotOf([])
    expect(adoptSnapshot('', snapshot)).toBe(snapshot)
    expect(mergeSnapshots(snapshot, [])).toBe(snapshot)
  })

  it('drops a link that is not to a web page', () => {
    const got = adoptSnapshot('kf3x9a', snapshotOf([], {
      groups: [groupOf('g', [], { url: 'javascript:alert(1)' }), groupOf('h', [], { url: 'https://x.example/1' })],
      progress: [{ group_key: 'g', updated_at: at, links: [{ label: 'bad', url: 'data:text/html,x' }, { label: 'good', url: 'http://x.example' }] }],
    }))
    expect(got.groups.map((g) => g.url)).toEqual([undefined, 'https://x.example/1'])
    expect(got.progress[0].links!.map((l) => l.label)).toEqual(['good'])
    const about = { timeline: [{ at, what: 'started', name: 'x', session_id: 'a' }], helpers: [{ id: 'b', name: 'x', agent: 'x', harness: 'claude', state: 'running', agent_exited: false, created_at: at }], same_work: [], nearby: [], ticket: { key: 'P-1', url: 'javascript:1' } } as unknown as About
    expect(adoptAbout('kf3x9a', about)).toMatchObject({ timeline: [{ session_id: 'kf3x9a~a' }], helpers: [{ id: 'kf3x9a~b' }], ticket: { key: 'P-1', url: undefined } })
  })

  it('keeps a message without a sender without one', () => {
    expect(adoptMessage('kf3x9a', { ...mail, from: undefined })).toMatchObject({ id: 'kf3x9a~m', to: 'kf3x9a~a', from: undefined })
  })
})

it('refuses what does not have the shape that the pages rely on', () => {
  const evil = snapshotOf([], { groups: [groupOf('g', [], { title: { evil: 1 } as never })] })
  expect(() => adoptSnapshot('kf3x9a', evil)).toThrow('does not understand')
  expect(() => adoptSession('kf3x9a', make({ name: [] as never }))).toThrow()
  expect(() => adoptMessage('kf3x9a', { ...mail, id: '\ud800' })).toThrow()
  expect(() => adoptAbout('kf3x9a', { timeline: null } as never)).toThrow()
})

describe('the live lists of several servers', () => {
  const own = snapshotOf([make({ id: 'a' })], { groups: [groupOf('g', ['a'])], needs_you: [waitOf({ key: 'late', since: '2026-06-27T12:05:00Z' })], recovery_count: 2 })
  const there = adoptSnapshot('kf3x9a', snapshotOf([make({ id: 'a' })], { groups: [groupOf('g', ['a'])], needs_you: [waitOf({ key: 'early', ledger_id: 'a' })], recovery_count: 5 }))

  it('are one list, whose groups stay apart, with what waits longest first', () => {
    const all = mergeSnapshots(own, [there])
    expect(all.sessions.map((s) => s.id)).toEqual(['a', 'kf3x9a~a'])
    expect(all.groups.map((g) => g.key)).toEqual(['g', 'kf3x9a~g'])
    expect(all.needs_you.map((w) => w.key)).toEqual(['kf3x9a~early', 'late'])
    expect(all.recovery_count).toBe(2)
  })

  it('have the projects of each, with its server', () => {
    const projects = [{ name: 'shop', folder: '/w/shop' }]
    const all = mergeSnapshots({ ...own, projects }, [adoptSnapshot('kf3x9a', snapshotOf([], { projects }))])
    expect(all.projects).toEqual([...projects, { ...projects[0], server: 'kf3x9a' }])
  })

  it('can be narrowed to one server', () => {
    const all = mergeSnapshots(own, [there])
    expect(onlyServer(all, 'kf3x9a')).toMatchObject({ sessions: [{ id: 'kf3x9a~a' }], groups: [{ key: 'kf3x9a~g' }], needs_you: [{ key: 'kf3x9a~early' }] })
    expect(onlyServer(all, '').sessions.map((s) => s.id)).toEqual(['a'])
  })
})

describe('a newer server with a word that is not known here', () => {
  const live = (more: object) => ({ ...make({ id: 'a' }), ...more }) as LiveSession
  const adopt = (session: object, more = {}) => adoptSnapshot('kf3x9a', snapshotOf([live(session), live({ id: 'b' })], more))

  it('keeps its list, and the session with it where another word will do', () => {
    const got = adopt({ permission_mode: 'dream', latest: { verb: 'paint', text: 'x' }, paused: { window: 'monthly', since: at }, mail: [mail, { ...mail, id: 'n', kind: 'song' }, { ...mail, id: 'o', state: 'lost' }] })
    expect(got.sessions.map((s) => s.id)).toEqual(['kf3x9a~a', 'kf3x9a~b'])
    expect(got.sessions[0]).toMatchObject({ permission_mode: '', latest: { verb: 'other', text: 'x' }, paused: { window: undefined, since: at }, mail: [{ id: 'kf3x9a~m' }] })
    expect(got.left_out).toBe(0)
  })

  it('leaves out and counts only the session that it cannot show, with what it waits for', () => {
    for (const word of [{ harness: 'gemini' }, { state: 'dreaming' }]) {
      const got = adopt(word, { groups: [groupOf('g', ['a', 'b'], { needs_you: 2 }), groupOf('only', ['a']), groupOf('h', ['b'], { kind: 'planet' as never })], needs_you: [waitOf({ key: 'x', ledger_id: 'a', group_key: 'g' }), waitOf({ key: 'y', ledger_id: 'b', group_key: 'g', asks: 'riddle' as never }), waitOf({ key: 'z', ledger_id: undefined, outside: true })] })
      expect(got.sessions.map((s) => s.id)).toEqual(['kf3x9a~b'])
      expect(got.groups).toMatchObject([{ key: 'kf3x9a~g', session_ids: ['kf3x9a~b'], needs_you: 1 }])
      // A group of a kind that is not known here is no group.
      expect(got.groups).toHaveLength(1)
      // Its question would lead to a page that cannot be opened.
      expect(got.needs_you).toMatchObject([{ key: 'kf3x9a~y', asks: 'dialog', ledger_id: 'kf3x9a~b' }, { key: 'kf3x9a~z' }])
      expect(got.left_out).toBe(1)
    }
  })

  it('cannot say itself how many were left out, and what has another shape is refused as before', () => {
    expect(adoptSnapshot('kf3x9a', { ...snapshotOf([]), left_out: { evil: 1 } as never }).left_out).toBe(0)
    for (const bad of [{ state: { evil: 1 } }, { harness: 7 }, { latest: { verb: {}, text: 'x' } }]) expect(() => adopt(bad)).toThrow('does not understand')
    for (const bad of [null, 'x', { sessions: 'x' }, { sessions: [null] }]) expect(() => adoptSnapshot('kf3x9a', bad as never)).toThrow('does not understand')
  })

  it('has a history and a page about a session without the parts that are new', () => {
    const past = (more: object) => ({ ...make({ id: 'a' }), end: { outcome: 'finished', at }, ...more })
    const got = adoptHistory('kf3x9a', { page: 1, limit: 25, total: 3, items: [past({ end: { outcome: 'evaporated', at } }), past({ id: 'b', harness: 'gemini' }), past({ id: 'c' })] } as never)
    expect(got.items.map((s) => [s.id, s.end?.outcome])).toEqual([['kf3x9a~a', undefined], ['kf3x9a~c', 'finished']])
    expect(got.left_out).toBe(1)
    const related = (id: string, more = {}) => ({ id, name: id, agent: 'x', harness: 'claude', state: 'dead', agent_exited: true, created_at: at, ...more })
    const about = { timeline: [{ at, what: 'sang', name: 'x' }, { at, what: 'started', name: 'x' }], parent: related('p', { harness: 'gemini' }), helpers: [related('h', { end: { outcome: 'evaporated', at } })], same_work: [related('s', { state: 'dreaming' })], nearby: [] }
    expect(adoptAbout('kf3x9a', about as never)).toMatchObject({ timeline: [{ what: 'started' }], parent: undefined, helpers: [{ id: 'kf3x9a~h', end: undefined }], same_work: [] })
  })

  it('is not opened when its page needs the word', () => {
    expect(adoptSession('kf3x9a', make({ permission_mode: 'dream' as never })).permission_mode).toBe('')
    expect(() => adoptSession('kf3x9a', make({ harness: 'gemini' as never }))).toThrow('does not understand')
  })
})

it('leads from a bell to the session on its server', () => {
  const bell = { id: 1, key: 'k', timestamp: '', edge: '', title: '', session_id: 'c', ledger_id: 'a', cwd: '', asks: 'question' as const, message: '' }
  expect(adoptBell(bell)).toBe(bell)
  expect(adoptBell({ ...bell, server: 'kf3x9a' }).ledger_id).toBe('kf3x9a~a')
  expect(adoptBell({ ...bell, server: 'kf3x9a', ledger_id: undefined }).ledger_id).toBeUndefined()
})
