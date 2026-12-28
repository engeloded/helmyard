import { act, renderHook } from '@testing-library/react'
import { useLayoutEffect } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError } from '../api/types'
import type { ServerStatus } from '../api/servers'
import type { Snapshot, Wait } from '../api/types'
import { useSeen } from '../hooks/useSeen'
import { make, snapshotOf, waitOf } from './homeWorld'

const api = vi.hoisted(() => ({ markSeen: vi.fn() }))
vi.mock('../api/client', () => api)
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

const use = (snapshot: Snapshot, servers?: ServerStatus[]) => {
  const rendered: Snapshot[] = []
  const useRecorded = ({ snapshot }: { snapshot: Snapshot }) => {
    const seen = useSeen(snapshot, servers)!
    // What is committed, which is all that the pages ever have.
    useLayoutEffect(() => void rendered.push(seen))
    return seen
  }
  return { ...renderHook(useRecorded, { initialProps: { snapshot } }), rendered }
}
const later = () => act(() => Promise.resolve())

describe('useSeen', () => {
  it('hides a finished turn of the open page at once, and says so once', async () => {
    const first = live([finished()])
    const { result, rerender, rendered } = use(first)
    // No render has it, so nothing flashes and nothing is announced.
    expect(rendered.every((snapshot) => snapshot.needs_you.length === 0)).toBe(true)
    expect(result.current.sessions[0].activity).toBe('idle')
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(1)
    expect(api.markSeen).toHaveBeenCalledWith('a', 'c|message|1')
  })

  it('keeps it hidden after the page is left, and posts a new turn again', async () => {
    const { result, rerender } = use(live([finished()]))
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

  it('waits until the page is looked at', async () => {
    visibility = 'hidden'
    const { result } = use(live([finished()]))
    await later()
    expect(result.current.needs_you).toHaveLength(1)
    expect(api.markSeen).not.toHaveBeenCalled()
    await show('visible')
    expect(result.current.needs_you).toEqual([])
    expect(api.markSeen).toHaveBeenCalledTimes(1)
  })

  it('leaves a question alone, and what stands on other pages', async () => {
    for (const snapshot of [live([waitOf({ ledger_id: 'a' })]), live([finished({ ledger_id: 'b' })], 'b'), live([finished(), waitOf({ key: 'q', ledger_id: 'a' })])]) {
      const { result, unmount } = use(snapshot)
      expect(result.current).toBe(snapshot)
      unmount()
    }
    await later()
    expect(api.markSeen).not.toHaveBeenCalled()
  })

  it('posts nothing to a server that does not say how its sessions stand', async () => {
    const { result } = use(snapshotOf([make({ id: 'a' })], { needs_you: [finished()] }))
    await later()
    expect(result.current.needs_you).toEqual([])
    expect(api.markSeen).not.toHaveBeenCalled()
  })

  it('names the wait to its own server in that server’s words, once it can be reached', async () => {
    open.ref = 'boxbox~a'
    const snapshot = live([finished({ key: 'boxbox~c|message|1', ledger_id: 'boxbox~a' })], 'boxbox~a')
    const away: ServerStatus = { key: 'boxbox', name: 'box', address: 'box', state: 'offline' }
    const off = use(snapshot, [away])
    await later()
    expect(off.result.current.needs_you).toEqual([])
    expect(api.markSeen).not.toHaveBeenCalled()
    off.unmount()
    use(snapshot, [{ ...away, state: 'online' }])
    await later()
    expect(api.markSeen).toHaveBeenCalledWith('boxbox~a', 'c|message|1')
  })

  // The server can find that the turn ended later than it first read, and list the wait again.
  it('says it again when a wait that was taken is still listed, or comes back', async () => {
    vi.useFakeTimers()
    const { rerender } = use(live([finished()]))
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
    const { rerender } = use(live([finished()]))
    await later()
    vi.advanceTimersByTime(60_000)
    rerender({ snapshot: live([finished()]) })
    await later()
    expect(api.markSeen).toHaveBeenCalledTimes(1)
  })

  it('asks again with a later list when the network failed', async () => {
    vi.useFakeTimers()
    api.markSeen.mockRejectedValue(new TypeError('offline'))
    const { rerender } = use(live([finished()]))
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
    use(live([finished()]))
    await later()
    await later()
    expect(getNotifications).toHaveBeenCalledWith({ tag: 'a' })
    expect(close).toHaveBeenCalled()
    Reflect.deleteProperty(navigator, 'serviceWorker')
  })
})
