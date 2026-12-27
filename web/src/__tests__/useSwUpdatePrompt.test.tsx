import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import { useSwUpdatePrompt } from '@/lib/useSwUpdatePrompt'
import type { UpdateSW } from '@/pwa/registerSW'

// The registerSW pub-sub is exercised directly in registerSW.test.ts; this
// hook's own contract is: subscribe on mount, unsubscribe on unmount, and
// surface exactly one sticky Toast with a Reload action that calls
// updateSW(true) — never any other shape, never auto-reload.
let capturedListener: ((updateSW: UpdateSW) => void) | undefined
const unsubscribeMock = vi.fn()
const onNeedRefreshMock = vi.fn((listener: (updateSW: UpdateSW) => void) => {
  capturedListener = listener
  return unsubscribeMock
})
const checkForUpdateMock = vi.fn()
vi.mock('@/pwa/registerSW', () => ({
  checkForUpdate: () => checkForUpdateMock(),
  onNeedRefresh: (listener: (updateSW: UpdateSW) => void) => onNeedRefreshMock(listener),
}))

describe('useSwUpdatePrompt', () => {
  beforeEach(() => {
    onNeedRefreshMock.mockClear()
    unsubscribeMock.mockClear()
    checkForUpdateMock.mockClear()
    capturedListener = undefined
  })

  it('subscribes to onNeedRefresh on mount', () => {
    const toast = vi.fn()
    renderHook(() => useSwUpdatePrompt(toast, 0))
    expect(onNeedRefreshMock).toHaveBeenCalledTimes(1)
    expect(toast).not.toHaveBeenCalled()
  })

  it('surfaces a sticky Toast with a Reload action when a new version is waiting', () => {
    const toast = vi.fn()
    renderHook(() => useSwUpdatePrompt(toast, 0))
    const updateSW = vi.fn(() => Promise.resolve()) as UpdateSW
    capturedListener!(updateSW)

    expect(toast).toHaveBeenCalledTimes(1)
    const call = toast.mock.calls[0][0]
    expect(call.title).toBe('Reload for the new version')
    expect(call.sticky).toBe(true)
    expect(call.key).toBe('sw-update')
    expect(call.action?.label).toBe('Reload')
  })

  it('the Reload action calls updateSW(true) — user-initiated only, never auto', () => {
    const toast = vi.fn()
    renderHook(() => useSwUpdatePrompt(toast, 0))
    const updateSW = vi.fn(() => Promise.resolve()) as UpdateSW
    capturedListener!(updateSW)

    expect(updateSW).not.toHaveBeenCalled()
    const call = toast.mock.calls[0][0]
    call.action.onClick()
    expect(updateSW).toHaveBeenCalledTimes(1)
    expect(updateSW).toHaveBeenCalledWith(true)
  })

  it('looks for a new version when the daemon comes back and when the page is shown again', () => {
    const { rerender, unmount } = renderHook(({ reconnects }) => useSwUpdatePrompt(vi.fn(), reconnects), { initialProps: { reconnects: 0 } })
    expect(checkForUpdateMock).not.toHaveBeenCalled()
    rerender({ reconnects: 1 })
    expect(checkForUpdateMock).toHaveBeenCalledTimes(1)

    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))
    expect(checkForUpdateMock).toHaveBeenCalledTimes(1)
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    expect(checkForUpdateMock).toHaveBeenCalledTimes(2)
    hidden.mockRestore()
    unmount()
    document.dispatchEvent(new Event('visibilitychange'))
    expect(checkForUpdateMock).toHaveBeenCalledTimes(2)
  })

  it('unsubscribes on unmount', () => {
    const toast = vi.fn()
    const { unmount } = renderHook(() => useSwUpdatePrompt(toast, 0))
    unmount()
    expect(unsubscribeMock).toHaveBeenCalledTimes(1)
  })
})
