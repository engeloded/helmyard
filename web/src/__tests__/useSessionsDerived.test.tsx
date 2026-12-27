import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Snapshot } from '../api/types'

const { getSnapshot, createWebSocket } = vi.hoisted(() => ({ getSnapshot: vi.fn(), createWebSocket: vi.fn() }))
vi.mock('../api/client', () => ({ getSnapshot, createWebSocket }))

import { useSessionsDerived } from '../hooks/useSessionsDerived'

const snap = (at: string) => ({ updated_at: at }) as Snapshot

describe('useSessionsDerived', () => {
  it('drops a poll that lands after the socket took over', async () => {
    let answer: (s: Snapshot) => void = () => {}
    getSnapshot.mockReturnValue(new Promise(() => {})).mockReturnValueOnce(new Promise<Snapshot>((resolve) => (answer = resolve)))
    createWebSocket.mockReturnValue({ close: () => {} })
    const { result, unmount } = renderHook(() => useSessionsDerived())
    const [onData, onError] = createWebSocket.mock.calls[0]
    act(() => onError())
    act(() => onData(snap('new')))
    act(() => onError()) // the socket fails again, and polling starts anew
    await act(async () => answer(snap('old')))
    expect(result.current.snapshot?.updated_at).toBe('new')
    unmount()
  })

  it('drops an older poll that answers after a newer one', async () => {
    vi.useFakeTimers()
    const answers: ((s: Snapshot) => void)[] = []
    getSnapshot.mockImplementation(() => new Promise<Snapshot>((resolve) => answers.push(resolve)))
    createWebSocket.mockClear()
    const { result, unmount } = renderHook(() => useSessionsDerived())
    act(() => createWebSocket.mock.calls[0][1]())
    act(() => vi.advanceTimersByTime(10_000))
    await act(async () => answers[1](snap('new')))
    await act(async () => answers[0](snap('old')))
    expect(result.current.snapshot?.updated_at).toBe('new')
    unmount()
    vi.useRealTimers()
  })
})
