import { describe, it, expect, vi, afterEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { useDaemonLiveness } from '../hooks/useDaemonLiveness'
import { tellOrigin, useTyped } from '../lib/tasks/origins'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('useDaemonLiveness', () => {
  it('starts in checking state', () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {}))) // never resolves
    const { result } = renderHook(() => useDaemonLiveness())
    expect(result.current.status).toBe('checking')
  })

  it('transitions to up when /healthz returns a fresh time', async () => {
    const freshTime = new Date(Date.now() - 3000).toISOString()
    vi.stubGlobal('fetch', vi.fn(() =>
      Promise.resolve({
        ok: true,
        json: () => Promise.resolve({ status: 'ok', ws_clients: 0, time: freshTime }),
      } as Response)
    ))

    const { result } = renderHook(() => useDaemonLiveness())
    await waitFor(() => expect(result.current.status).toBe('up'), { timeout: 10000 })
  })

  it('transitions to down when fetch throws', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('network error'))))

    const { result } = renderHook(() => useDaemonLiveness())
    await waitFor(() => expect(result.current.status).toBe('down'), { timeout: 10000 })
    expect(result.current.lastContactAgo).toBeNull()
  })

  it('stays up despite a skewed server clock (successful fetch ⇒ daemon reachable)', async () => {
    // Daemon clock is 60s behind the browser (or the browser is 60s ahead).
    // A successful /healthz still means the daemon is reachable right now, so
    // staleness must be measured against the local fetch time, not the server
    // wall clock — status must NOT flip to down.
    const skewedServerTime = new Date(Date.now() - 60000).toISOString()
    vi.stubGlobal('fetch', vi.fn(() =>
      Promise.resolve({
        ok: true,
        json: () => Promise.resolve({ status: 'ok', ws_clients: 0, time: skewedServerTime }),
      } as Response)
    ))

    const { result } = renderHook(() => useDaemonLiveness())
    await waitFor(() => expect(result.current.status).toBe('up'), { timeout: 10000 })
    // lastContactAgo is measured from the local fetch (≈0), not the 60s skew.
    expect(result.current.lastContactAgo).toBe(0)
  })

  it('stores healthz response when up', async () => {
    const freshTime = new Date(Date.now() - 1000).toISOString()
    const mockHealthz = { status: 'ok', ws_clients: 3, time: freshTime }
    vi.stubGlobal('fetch', vi.fn(() =>
      Promise.resolve({
        ok: true,
        json: () => Promise.resolve(mockHealthz),
      } as Response)
    ))

    const { result } = renderHook(() => useDaemonLiveness())
    await waitFor(() => expect(result.current.healthz).not.toBeNull(), { timeout: 10000 })
    expect(result.current.healthz?.ws_clients).toBe(3)
  })

  it('ends what is open for the tickets only when the daemon says that there are none', async () => {
    sessionStorage.clear()
    tellOrigin('P', 'of')
    const told = vi.fn()
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve({ ok: true, json: () => Promise.resolve(told()) } as Response)))
    const shown = (answer: object) => {
      told.mockReturnValue(answer)
      return renderHook(() => {
        useTyped(() => [{ project: 'P', label: 'A-1, comment', text: 'typed' }])
        return useDaemonLiveness()
      })
    }
    // Without a login it says nothing more.
    const first = shown({ status: 'ok' })
    await waitFor(() => expect(first.result.current.status).toBe('up'))
    expect(sessionStorage).toHaveLength(0)
    first.unmount()
    const second = shown({ status: 'ok', tasks: 'off' })
    await waitFor(() => expect(second.result.current.status).toBe('up'))
    expect(sessionStorage.getItem('sessionbay.kept-typed')).toContain('typed')
    sessionStorage.clear()
  })
})
