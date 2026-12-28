import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Bell, Wait } from '../api/types'
import { useNotifications } from '../hooks/useNotifications'
import { openBells } from '../lib/openBells'

const api = vi.hoisted(() => ({ getNotifications: vi.fn(), dismissNotification: vi.fn(), clearNotifications: vi.fn(), createNotificationsWebSocket: vi.fn() }))
vi.mock('../api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const bell = (id: number, more: Partial<Bell> = {}): Bell => ({ id, key: `k${id}`, timestamp: AT, edge: 'needs_human', title: '', ledger_id: 'a', session_id: 'c', cwd: '/w', asks: 'dialog', message: '', ...more })
const wait = (key: string, more: Partial<Wait> = {}): Wait => ({ key, name: '', ledger_id: 'a', session_id: 'c', cwd: '/w', asks: 'dialog', message: '', since: AT, outside: false, ...more })
const ids = (bells: Bell[]) => bells.map((b) => b.id)

describe('openBells', () => {
  it('leaves out a question that was answered, also when the session asks another', () => {
    expect(ids(openBells([bell(2), bell(1)], [wait('k2')]))).toEqual([2])
    expect(ids(openBells([bell(2), bell(1)], []))).toEqual([])
  })

  it('keeps everything while nobody knows what waits', () => {
    expect(ids(openBells([bell(1)], null))).toEqual([1])
  })

  it('keeps a usage limit and a message that did not arrive', () => {
    expect(ids(openBells([bell(1, { asks: 'limit' }), bell(2, { asks: 'message', session_id: '' })], []))).toEqual([1, 2])
  })

  it('keeps those of a server until its live list has been here', () => {
    const far = bell(1, { key: 'kf3x9a~k1', server: 'kf3x9a' })
    expect(ids(openBells([far, bell(2)], []))).toEqual([1])
    expect(ids(openBells([far, bell(2)], [], ['kf3x9a']))).toEqual([])
    expect(ids(openBells([far], [wait('kf3x9a~k1')], ['kf3x9a']))).toEqual([1])
  })

  it('goes by the session for a bell of an older daemon', () => {
    const old = bell(1, { key: undefined })
    expect(ids(openBells([old], [wait('x')]))).toEqual([1])
    expect(ids(openBells([old], [wait('x', { ledger_id: 'b' })]))).toEqual([])
    expect(ids(openBells([old], [wait('x', { asks: 'message' })]))).toEqual([])
  })
})

describe('a bell of a pull request', () => {
  it('stays whatever waits, since the daemon takes it down itself', () => {
    const pull = { ...bell(2), asks: 'pr_failed' as const, session_id: '' }
    expect(openBells([pull], [])).toEqual([pull])
  })

  it('leaves the list when the pull requests change', async () => {
    api.createNotificationsWebSocket.mockImplementation(() => ({ close: () => {} }))
    api.getNotifications.mockResolvedValue({ items: [] })
    const { rerender } = renderHook(({ stamp }) => useNotifications(false, null, undefined, stamp), { initialProps: { stamp: 'a' } })
    api.getNotifications.mockClear()
    rerender({ stamp: 'a' })
    expect(api.getNotifications).not.toHaveBeenCalled()
    rerender({ stamp: 'b' })
    await waitFor(() => expect(api.getNotifications).toHaveBeenCalledTimes(1))
  })
})

describe('useNotifications', () => {
  let say: (bell: Bell) => void
  beforeEach(() => {
    api.createNotificationsWebSocket.mockImplementation((onData: (bell: Bell) => void) => {
      say = onData
      return { close: () => {} }
    })
  })

  it('no longer counts or lists a question once it is answered', async () => {
    const { result, rerender } = renderHook(({ waits }) => useNotifications(false, waits), { initialProps: { waits: [wait('k1')] as Wait[] } })
    act(() => say(bell(1)))
    await waitFor(() => expect(result.current.unread).toBe(1))
    rerender({ waits: [] })
    expect(result.current.unread).toBe(0)
    expect(result.current.items).toEqual([])
  })
})
