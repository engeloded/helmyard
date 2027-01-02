import { describe, expect, it } from 'vitest'
import type { LiveSession, Snapshot } from '../api/types'
import { isAbout, isMessage, isSession, isSnapshot } from '../lib/remoteShape'
import { groupOf, make, snapshotOf, waitOf } from './homeWorld'

const at = '2026-06-27T12:00:00Z'
const full = (): Snapshot =>
  snapshotOf(
    [{ ...make({ id: 'a', exit_code: 1, temporary: true }), latest: { verb: 'run', text: 'x' }, paused: { rate: true, window: 'weekly', since: at }, last_activity: at, activity_held: true, mail: [{ id: 'm', kind: 'message', to: 'a', state: 'waiting', says: 'x', created_at: at, expires_at: at }] } as LiveSession, make({ id: 'b', permission_mode: '' as never })],
    { groups: [groupOf('g', ['a'], { last_activity: at })], needs_you: [waitOf({ ledger_id: 'a' })], progress: [{ session: 'a', group_key: 'g', steps: ['x'], current: 1, links: [{ label: 'x', url: 'https://x.example' }], updated_at: at }] },
  )

/** Every place in it, each of which is spoilt once. */
function* places(value: unknown, path: (string | number)[] = []): Generator<(string | number)[]> {
  if (path.length > 0) yield path
  if (value && typeof value === 'object') for (const [key, inner] of Object.entries(value)) yield* places(inner, [...path, Array.isArray(value) ? Number(key) : key])
}
const spoil = (value: Snapshot, path: (string | number)[], bad: unknown): unknown => {
  const copy = structuredClone(value) as never
  const holder = path.slice(0, -1).reduce<Record<string | number, never>>((inner, key) => inner[key], copy)
  holder[path.at(-1)!] = bad as never
  return copy
}

describe('the live list of another server', () => {
  it('is taken as SessionBay sends it, also with fields that are new', () => {
    expect(isSnapshot(full())).toBe(true)
    expect(isSnapshot({ ...full(), new_field: { a: 1 } })).toBe(true)
    expect(isSnapshot(snapshotOf([]))).toBe(true)
  })

  it('is refused with an object in the place of anything that is shown', () => {
    const bad = { evil: { toString: 'x' } }
    for (const path of places(full())) expect([path.join('.'), isSnapshot(spoil(full(), path, bad))]).toEqual([path.join('.'), false])
  })

  it('is refused with ids, times and words that the pages cannot use', () => {
    const spoilt: [(string | number)[], unknown][] = [
      [['sessions', 0, 'id'], '\ud800'], [['sessions', 0, 'id'], '../x'], [['sessions', 0, 'id'], ''], [['needs_you', 0, 'since'], 'soon'], [['updated_at'], 'x'],
      [['sessions', 0, 'state'], 'constructor'], [['groups', 0, 'kind'], 'toString'], [['sessions'], null], [['groups', 0, 'session_ids'], 'a'],
    ]
    for (const [path, bad] of spoilt) expect([path, isSnapshot(spoil(full(), path, bad))]).toEqual([path, false])
    for (const other of [null, [], 'x', 1, undefined]) expect(isSnapshot(other)).toBe(false)
  })
})

it('takes the further folders of a project, and a server that sends none', () => {
  const place = (more: object) => ({ sessions: [], needs_you: [], groups: [], progress: [], recovery_count: 0, unparseable_count: 0, updated_at: at, projects: [{ name: 'p', folder: '/w', ...more }] })
  expect(isSnapshot(place({}))).toBe(true)
  expect(isSnapshot(place({ folders: ['/x'] }))).toBe(true)
  expect(isSnapshot(place({ folders: [1] }))).toBe(false)
})

it('looks at a session, what is about it and its messages in the same way', () => {
  expect(isSession(make())).toBe(true)
  expect(isSession(make({ label: {} as never }))).toBe(false)
  const about = { timeline: [{ at, what: 'started', name: 'x' }], helpers: [], same_work: [], nearby: [{ id: 'a', name: 'x', agent: 'c', harness: 'claude', state: 'dead', agent_exited: true, created_at: at, end: { outcome: 'finished', at } }], ticket: { key: 'P-1' } }
  expect(isAbout(about)).toBe(true)
  expect(isAbout({ ...about, ticket: { key: {} } })).toBe(false)
  expect(isMessage({ id: 'm', kind: 'notice', to: 'a', state: 'waiting', says: 'x', created_at: at, expires_at: at })).toBe(true)
  expect(isMessage({ id: 'm', to: 'a' })).toBe(false)
})
