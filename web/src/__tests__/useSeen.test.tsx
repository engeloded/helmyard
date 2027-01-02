import { act, renderHook } from '@testing-library/react'
import { useLayoutEffect } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError } from '../api/types'
import type { ServerStatus } from '../api/servers'
import type { Snapshot, Wait } from '../api/types'
import { useSeen } from '../hooks/useSeen'
import { make, snapshotOf, waitOf } from './homeWorld'

const api = vi.hoisted(() => ({ markSeen: vi.fn() }))
vi.mock('../api/seen', () => api)
const open = vi.hoisted(() => ({ ref: undefined as string | undefined }))
vi.mock('../hooks/useOpenSession', () => ({ useOpenSession: () => open.ref }))

let visibility: DocumentVisibilityState = 'visible'
const show = (state: DocumentVisibilityState) => act(() => {
  visibility = state
  document.dispatchEvent(new Event('visibilitychange'))
})

const finished = (more: Partial<Wait> = {}) => waitOf({ key: 'c|message|1', ledger_id: 'a', asks: 'message', ...more })
const live = (waits: Wait[], id = 'a'): Snapshot => snapshotOf([{ ...make({ id }), activity: 'finished' }], { needs_you: waits })

beforeEach(() => {
  visibility = 'visible'
  open.ref = 'a'
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility)
  api.markSeen.mockReset().mockResolvedValue(undefined)
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const mount = (snapshot: Snapshot, servers?: ServerStatus[], minutes = 5) => {
  const rendered: Snapshot[] = []
  const useRecorded = ({ snapshot }: { snapshot: Snapshot }) => {
    const seen = useSeen(snapshot, servers, minutes)!
    // What is committed, which is all that the pages ever have.
    useLayoutEffect(() => void rendered.push(seen))
    return seen
  }
  return { ...renderHook(useRecorded, { initialProps: { snapshot } }), rendered }
}
const later = () => act(() => Promise.resolve())

describe('useSeen', () => {
  it('keeps a finished turn of a session that still runs, for the bell, until its page is looked at', async () => {
    const running = snapshotOf([{ ...make({ id: 'a' }), activity: 'working' }], { needs_you: [finished()] })
    open.ref = undefined
    const { result, rerender } = mount(running)
    await later()
    expect(result.current.needs_you).toHaveLength(1)
    expect(api.markSeen).not.toHaveBeenCalled()
    open.ref = 'a'
    rerender({ snapshot: { ...running } })
    await later()
    expect(result.current.needs_you).toEqual([])
    expect(result.current.sessions[0]?.activity).toBe('working')
    expect(api.markSeen).toHaveBeenCalledWith('a', 'c|message|1')
  })

  it('hides a finished turn of the open page at once, and says so once', async () => {
    const first = live([finished()])
    const { result, rerender, rendered } = mount(first)
    // No render has it, so nothing flashes and nothing is announced.
    expect(rendered.every((snapshot) => snapshot.needs_you.length === 0)).toBe(true)
    expect(result.current.sessions[0].activity).toBe('idle')
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(1)
    expect(api.markSeen).toHaveBeenCalledWith('a', 'c|message|1')
  })

  it('keeps it hidden after the page is left, and posts a new turn again', async () => {
    const { result, rerender } = mount(live([finished()]))
    open.ref = undefined
    rerender({ snapshot: live([finished()]) })
    expect(result.current.needs_you).toEqual([])
    rerender({ snapshot: live([finished({ key: 'c|message|2' })]) })
    expect(result.current.needs_you).toHaveLength(1)
    open.ref = 'a'
    rerender({ snapshot: live([finished({ key: 'c|message|2' })]) })
    await later()
    expect(result.current.needs_you).toEqual([])
    expect(api.markSeen).toHaveBeenCalledTimes(2)
  })

  it('leaves a manually reopened turn unread until re-entry, even if its marker changes', async () => {
    const idle = snapshotOf([{ ...make({ id: 'a' }), activity: 'idle', seen_end_key: 'turn-1' }])
    const { result, rerender } = mount(idle)
    const reopened = live([finished({ turn_key: 'turn-1', key: 'rewritten-marker' })])
    rerender({ snapshot: reopened })
    await later()
    expect(result.current.needs_you).toHaveLength(1)
    expect(api.markSeen).not.toHaveBeenCalled()
    open.ref = undefined
    rerender({ snapshot: reopened })
    open.ref = 'a'
    rerender({ snapshot: reopened })
    await later()
    expect(result.current.needs_you).toEqual([])
    expect(api.markSeen).toHaveBeenCalledWith('a', 'rewritten-marker')
  })

  it('keeps a second mark of the open page, which has the same turn key', async () => {
    const idle = snapshotOf([{ ...make({ id: 'a' }), activity: 'idle', seen_end_key: 'c|unread' }])
    const { result, rerender } = mount(idle)
    for (const key of ['first-mark', 'second-mark']) {
      rerender({ snapshot: live([finished({ turn_key: 'c|unread', key })]) })
      await later()
      expect(result.current.needs_you).toHaveLength(1)
      rerender({ snapshot: idle }) // read on another device
    }
    expect(api.markSeen).not.toHaveBeenCalled()
  })

  it('waits until the page is looked at', async () => {
    visibility = 'hidden'
    const { result } = mount(live([finished()]))
    await later()
    expect(result.current.needs_you).toHaveLength(1)
    expect(api.markSeen).not.toHaveBeenCalled()
    await show('visible')
    expect(result.current.needs_you).toEqual([])
    expect(api.markSeen).toHaveBeenCalledTimes(1)
  })

  it('leaves a question alone, and what stands on other pages', async () => {
    for (const snapshot of [live([waitOf({ ledger_id: 'a' })]), live([finished({ ledger_id: 'b' })], 'b'), live([finished(), waitOf({ key: 'q', ledger_id: 'a' })])]) {
      const { result, unmount } = mount(snapshot)
      expect(result.current).toBe(snapshot)
      unmount()
    }
    await later()
    expect(api.markSeen).not.toHaveBeenCalled()
  })

  it('posts nothing to a server that does not say how its sessions stand', async () => {
    const { result } = mount(snapshotOf([make({ id: 'a' })], { needs_you: [finished()] }))
    await later()
    expect(result.current.needs_you).toEqual([])
    expect(api.markSeen).not.toHaveBeenCalled()
  })

  it('names the wait to its own server in that server’s words, once it can be reached', async () => {
    open.ref = 'boxbox~a'
    const snapshot = live([finished({ key: 'boxbox~c|message|1', ledger_id: 'boxbox~a' })], 'boxbox~a')
    const away: ServerStatus = { key: 'boxbox', name: 'box', address: 'box', state: 'offline' }
    const off = mount(snapshot, [away])
    await later()
    expect(off.result.current.needs_you).toEqual([])
    expect(api.markSeen).not.toHaveBeenCalled()
    off.unmount()
    mount(snapshot, [{ ...away, state: 'online' }])
    await later()
    expect(api.markSeen).toHaveBeenCalledWith('boxbox~a', 'c|message|1')
  })

  // The server can find that the turn ended later than it first read, and list the wait again.
  it('says it again when a wait that was taken is still listed, or comes back', async () => {
    vi.useFakeTimers()
    const { rerender } = mount(live([finished()]))
    await later()
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(5_000)
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(2)
    rerender({ snapshot: live([]) })
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(3)
  })

  it.each([403, 404])('does not ask again after %i', async (status) => {
    vi.useFakeTimers()
    api.markSeen.mockRejectedValue(new APIError('no', status, {}))
    const { rerender } = mount(live([finished()]))
    await later()
    vi.advanceTimersByTime(60_000)
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(1)
  })

  it('asks again with a later list when the network failed', async () => {
    vi.useFakeTimers()
    api.markSeen.mockRejectedValue(new TypeError('offline'))
    const { rerender } = mount(live([finished()]))
    await later()
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(5_000)
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(2)
  })

  it('closes the pop-ups of the open session', async () => {
    const close = vi.fn()
    const getNotifications = vi.fn(() => Promise.resolve([{ close }]))
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: { getRegistration: () => Promise.resolve({ getNotifications }) } })
    mount(live([finished()]))
    await later()
    await later()
    expect(getNotifications).toHaveBeenCalledWith({ tag: 'a' })
    expect(close).toHaveBeenCalled()
    Reflect.deleteProperty(navigator, 'serviceWorker')
  })
})

// A page that stays open on a desk is visible, and yet nobody looks at it.
describe('useSeen and who is there', () => {
  const MINUTE = 60_000
  const pass = (ms: number) => act(() => void vi.advanceTimersByTime(ms))
  const input = (event: Event, target: EventTarget = window) => act(() => void target.dispatchEvent(event))
  const move = (screenX: number) => new MouseEvent('pointermove', { screenX, screenY: 5 })

  /** A page that was open on a session of which nothing was finished, and then left alone. */
  const left = async (minutes = 5) => {
    vi.useFakeTimers()
    const page = mount(live([]), undefined, minutes)
    await pass(6 * MINUTE)
    page.rerender({ snapshot: live([finished()]) })
    await later()
    return page
  }

  it('does not count a visible page that was given no input for that long', async () => {
    const { result } = await left()
    expect(result.current.needs_you).toHaveLength(1)
    expect(api.markSeen).not.toHaveBeenCalled()
  })

  it.each(['keydown', 'pointerdown', 'wheel', 'touchstart', 'touchmove'])('marks it at once on %s, also where the target keeps the event', async (type) => {
    const { result } = await left()
    const inside = document.body.appendChild(document.createElement('textarea'))
    inside.addEventListener(type, (event) => event.stopPropagation())
    await input(new Event(type, { bubbles: true }), inside)
    expect(result.current.needs_you).toEqual([])
    expect(api.markSeen).toHaveBeenCalledTimes(1)
    inside.remove()
  })

  it('takes a pointer that moved, and not one that the page moved under', async () => {
    vi.useFakeTimers()
    const { result, rerender } = mount(live([]))
    await input(move(10))
    await pass(6 * MINUTE)
    rerender({ snapshot: live([finished()]) })
    await input(move(10))
    expect(result.current.needs_you).toHaveLength(1)
    await input(move(11))
    expect(result.current.needs_you).toEqual([])
  })

  it('does not take what a program does by itself', async () => {
    const { result } = await left()
    for (const type of ['scroll', 'focus', 'focusin', 'resize']) await input(new Event(type, { bubbles: true }), document.body)
    expect(result.current.needs_you).toHaveLength(1)
  })

  it('takes a return to the page, and the opening of a session', async () => {
    const back = await left()
    await show('hidden')
    await show('visible')
    expect(back.result.current.needs_you).toEqual([])
    back.unmount()

    // Back to a window that stayed in sight, on another screen.
    const other = await left()
    await input(new Event('focus'))
    expect(other.result.current.needs_you).toEqual([])
    other.unmount()

    open.ref = undefined
    const { result, rerender } = await left()
    open.ref = 'a'
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(result.current.needs_you).toEqual([])
  })

  it('counts from the last input, and as long as set', async () => {
    vi.useFakeTimers()
    const { result, rerender } = mount(live([]), undefined, 2)
    await pass(MINUTE)
    await input(new Event('keydown'))
    await pass(MINUTE * 1.5)
    rerender({ snapshot: live([finished()]) })
    expect(result.current.needs_you).toEqual([])
    await pass(MINUTE)
    rerender({ snapshot: live([finished({ key: 'c|message|2' })]) })
    expect(result.current.needs_you).toHaveLength(1)
  })

  it('asks for a visible page only when set to 0', async () => {
    const { result } = await left(0)
    expect(result.current.needs_you).toEqual([])
  })
})
