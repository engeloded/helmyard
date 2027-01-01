import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type Bell, type Wait } from '../api/types'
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

describe('openBells for a new device', () => {
  it('keeps it until it is dismissed, as it waits for nobody', () => {
    const entry = bell(1, { asks: 'new_device', edge: 'new_device', key: 'device|abc', session_id: '', ledger_id: undefined, cwd: '' })
    expect(ids(openBells([entry], []))).toEqual([1])
    expect(ids(openBells([entry], [wait('k9')]))).toEqual([1])
  })
})

describe('the badge for a new device', () => {
  let say: (bell: Bell) => void
  let feed: { close: () => void; onopen?: (() => void) | null }
  const device = (id: number, more: Partial<Bell> = {}) => bell(id, { asks: 'new_device', edge: 'new_device', session_id: '', ledger_id: undefined, ...more })
  const start = async (items: Bell[], open = false) => {
    api.getNotifications.mockResolvedValue({ items })
    const hook = renderHook((props) => useNotifications(props.open, []), { initialProps: { open } })
    await waitFor(() => expect(hook.result.current.loading).toBe(false))
    return hook
  }
  beforeEach(() => {
    localStorage.clear()
    api.dismissNotification.mockResolvedValue(undefined)
    api.clearNotifications.mockResolvedValue(undefined)
    feed = { close: () => {} }
    api.createNotificationsWebSocket.mockImplementation((onData: (bell: Bell) => void) => {
      say = onData
      return feed
    })
  })
  afterEach(() => vi.restoreAllMocks())

  /** Asks anew, does `meanwhile`, and gives the way to answer. */
  const onItsWay = async (meanwhile: () => unknown) => {
    let answer: (list: { items: Bell[] }) => void = () => {}
    api.getNotifications.mockReturnValueOnce(new Promise((done) => (answer = done)))
    act(() => feed.onopen?.())
    await meanwhile()
    return (items: Bell[]) => act(async () => answer({ items }))
  }

  it('takes what is there at the first poll as seen where nothing is known', async () => {
    const { result } = await start([device(5), bell(4, { asks: 'limit' })])
    expect(result.current.unread).toBe(0)
    expect(localStorage.getItem('sessionbay-bell-seen')).toBe('5')
  })

  it('counts a device that came while no page was open, and nothing else', async () => {
    localStorage.setItem('sessionbay-bell-seen', '3')
    const { result } = await start([device(5), bell(4, { asks: 'limit' }), device(2)])
    expect(result.current.unread).toBe(1)
  })

  it('counts from the start of a browser that found the bell empty', async () => {
    await start([])
    expect(localStorage.getItem('sessionbay-bell-seen')).toBe('0')
  })

  it('counts one that also came live only once', async () => {
    localStorage.setItem('sessionbay-bell-seen', '3')
    const { result } = await start([])
    act(() => say(device(5)))
    expect(result.current.unread).toBe(1)
  })

  it('is read once the bell was open, also after a reload', async () => {
    localStorage.setItem('sessionbay-bell-seen', '3')
    const hook = await start([device(5)])
    hook.rerender({ open: true })
    await waitFor(() => expect(localStorage.getItem('sessionbay-bell-seen')).toBe('5'))
    hook.rerender({ open: false })
    expect(hook.result.current.unread).toBe(0)
    hook.unmount()
    const again = await start([device(5)])
    expect(again.result.current.unread).toBe(0)
  })

  it('asks again each time the live feed opens, for what came in the gap', async () => {
    localStorage.setItem('sessionbay-bell-seen', '3')
    const feeds: { onopen?: () => void }[] = []
    api.createNotificationsWebSocket.mockImplementation(() => {
      const feed: { close: () => void; onopen?: () => void } = { close: () => {} }
      feeds.push(feed)
      return feed
    })
    const { result } = await start([])
    api.getNotifications.mockResolvedValue({ items: [device(5)] })
    act(() => feeds[0].onopen?.())
    await waitFor(() => expect(result.current.unread).toBe(1))
  })

  it('keeps what came live while an answer was on its way, and only that', async () => {
    const { result } = await start([device(5), device(4)])
    let answer: (list: { items: Bell[] }) => void = () => {}
    api.getNotifications.mockReturnValue(new Promise((done) => (answer = done)))
    act(() => feed.onopen?.())
    act(() => say(device(6)))
    await act(async () => answer({ items: [device(5)] }))
    expect(ids(result.current.items)).toEqual([6, 5])
  })

  it('does not count the login of this very browser', async () => {
    localStorage.setItem('sessionbay-bell-seen', '3')
    const { result } = await start([device(6, { own: true }), device(5)])
    expect(result.current.unread).toBe(1)
  })

  it('does not count what came while the bell was open', async () => {
    const hook = await start([], true)
    act(() => say(device(5)))
    hook.rerender({ open: false })
    expect(hook.result.current.unread).toBe(0)
  })

  it('does not go back behind what another tab has seen', async () => {
    const hook = await start([device(5)])
    localStorage.setItem('sessionbay-bell-seen', '9')
    hook.rerender({ open: true })
    await act(async () => {})
    expect(localStorage.getItem('sessionbay-bell-seen')).toBe('9')
  })

  it('does not count the own login when it came live first', async () => {
    const { result } = await start([])
    act(() => say(device(5)))
    api.getNotifications.mockResolvedValue({ items: [device(5, { own: true })] })
    act(() => feed.onopen?.())
    await waitFor(() => expect(result.current.items[0].own).toBe(true))
    expect(result.current.unread).toBe(0)
  })

  it('shows once what came live and is in the answer too, and drops what is gone elsewhere', async () => {
    const { result } = await start([device(5), device(4)])
    const answer = await onItsWay(() => act(() => say(device(6))))
    await answer([device(6), device(4)])
    expect(ids(result.current.items)).toEqual([6, 4])
  })

  it('does not bring back what was dismissed or cleared while an answer was on its way', async () => {
    const { result } = await start([device(5), device(4)])
    const first = await onItsWay(() => act(() => result.current.dismiss(5)))
    await first([device(5), device(4)])
    expect(ids(result.current.items)).toEqual([4])
    const second = await onItsWay(() => act(() => result.current.clearAll()))
    await second([device(4)])
    expect(result.current.items).toEqual([])
  })

  it('brings back what could not be dismissed', async () => {
    const { result } = await start([device(5)])
    api.dismissNotification.mockRejectedValueOnce(new Error('offline'))
    await act(() => result.current.dismiss(5))
    await waitFor(() => expect(ids(result.current.items)).toEqual([5]))
    api.clearNotifications.mockRejectedValueOnce(new Error('offline'))
    await act(() => result.current.clearAll())
    await waitFor(() => expect(ids(result.current.items)).toEqual([5]))
  })

  it('brings all back when two clears at once fail', async () => {
    const { result } = await start([device(5)])
    const fail: (() => void)[] = []
    api.clearNotifications.mockImplementation(() => new Promise((_, no) => fail.push(() => no(new Error('offline')))))
    act(() => void result.current.clearAll())
    act(() => say(device(6)))
    act(() => void result.current.clearAll())
    api.getNotifications.mockResolvedValue({ items: [device(6), device(5)] })
    await act(async () => fail[0]())
    await act(async () => fail[1]())
    await waitFor(() => expect(ids(result.current.items)).toEqual([6, 5]))
  })

  it('leaves away what was dismissed on another device', async () => {
    const { result } = await start([device(5), device(4)])
    api.dismissNotification.mockRejectedValueOnce(new APIError('not found', 404))
    const answer = await onItsWay(() => act(() => result.current.dismiss(5)))
    await answer([device(5), device(4)])
    expect(ids(result.current.items)).toEqual([4])
  })

  it('takes nothing from a feed that it has left', async () => {
    const hook = await start([])
    api.getNotifications.mockClear()
    const { onopen } = feed
    hook.unmount()
    expect(onopen).toBeTypeOf('function')
    expect(feed.onopen).toBeNull()
  })

  it('does no harm where the storage throws', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied')
    })
    const { result } = await start([device(5)])
    expect(result.current.unread).toBe(0)
    act(() => say(device(6)))
    expect(result.current.unread).toBe(1)
  })
})
