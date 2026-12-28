import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ServerStatus } from '../api/servers'
import type { PastSession, Snapshot } from '../api/types'
import { useRecent } from '../hooks/useRecent'

const getHistory = vi.hoisted(() => vi.fn())
vi.mock('../api/client', () => ({ getHistory }))

const server = (key: string, extra: Partial<ServerStatus> = {}): ServerStatus => ({ key, name: key, address: key, state: 'online', ...extra })
const ended = (id: string, minute: number) => ({ id, updated_at: `2026-06-27T12:${minute}:00Z` }) as PastSession
const NOW = null as Snapshot | null
const asked = (key: string) => getHistory.mock.calls.filter(([, server]) => server === key).length

/** What each server answers now. */
let answers: Record<string, () => Promise<{ items: PastSession[] }>>
const says = (...items: PastSession[]) => () => Promise.resolve({ items })
const hangs = () => new Promise<never>(() => {})

beforeEach(() => {
  vi.useFakeTimers()
  answers = { a: says(ended('a~1', 30)), b: says(ended('b~1', 20)) }
  getHistory.mockReset().mockImplementation((_query: unknown, key: string) => answers[key]())
})
afterEach(() => vi.useRealTimers())

const OWN = [ended('own', 25)]
const settle = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms))
async function show(servers: ServerStatus[]) {
  const hook = renderHook(({ servers, only, changes }: { servers: ServerStatus[]; only: string | null; changes: number }) => useRecent(OWN, servers, only, NOW, changes).map(({ id }) => id), { initialProps: { servers, only: null as string | null, changes: 0 } })
  await settle()
  return hook
}

it('has those of each server among its own, the latest first', async () => {
  const { result } = await show([server('a'), server('b')])
  expect(result.current).toEqual(['a~1', 'own', 'b~1'])
})

it('does not wait for a server that hangs, and asks it again later', async () => {
  answers.b = hangs
  const { result } = await show([server('a'), server('b')])
  expect(result.current).toEqual(['a~1', 'own'])
  await settle(40_000)
  expect([asked('a'), asked('b')]).toEqual([3, 1])
  answers.b = says(ended('b~2', 40))
  await settle(20_000)
  expect(result.current).toEqual(['b~2', 'a~1', 'own'])
})

it('keeps what a server said when it fails once', async () => {
  const { result } = await show([server('a'), server('b')])
  answers.b = () => Promise.reject(new Error('lost'))
  await settle(20_000)
  expect(asked('b')).toBe(2)
  expect(result.current).toEqual(['a~1', 'own', 'b~1'])
})

it('drops those of a server that goes, and leaves the others alone', async () => {
  const { result, rerender } = await show([server('a'), server('b')])
  rerender({ servers: [server('a'), server('b', { state: 'offline' })], only: null, changes: 0 })
  expect(result.current).toEqual(['a~1', 'own'])
  answers.b = hangs
  rerender({ servers: [server('a'), server('b')], only: null, changes: 0 })
  expect(result.current).toEqual(['a~1', 'own', 'b~1'])
  expect([asked('a'), asked('b')]).toEqual([1, 2])
})

it('narrows to one server at once', async () => {
  const { result, rerender } = await show([server('a'), server('b')])
  rerender({ servers: [server('a'), server('b')], only: 'b', changes: 0 })
  expect(result.current).toEqual(['b~1'])
  rerender({ servers: [server('a'), server('b')], only: '', changes: 0 })
  expect(result.current).toEqual(['own'])
})

it('asks once more for what changed while an answer was on its way', async () => {
  let answer = (_: { items: PastSession[] }) => {}
  answers.a = () => new Promise((resolve) => { answer = resolve })
  const { result, rerender } = await show([server('a')])
  for (const changes of [1, 2, 3]) rerender({ servers: [server('a')], only: null, changes })
  expect(asked('a')).toBe(1)
  answers.a = says(ended('a~2', 50))
  answer({ items: [ended('a~1', 30)] })
  await settle()
  expect(asked('a')).toBe(2)
  expect(result.current).toEqual(['a~2', 'own'])
})

it('asks no server that is of another version', async () => {
  await show([server('a', { update: 'there' })])
  await settle(60_000)
  expect(getHistory).not.toHaveBeenCalled()
})
