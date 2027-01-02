import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { BrowserRuntime } from '@/api/browser'
import { useBrowserRuntime } from '@/hooks/useBrowserRuntime'

const api = vi.hoisted(() => ({
  getBrowserRuntime: vi.fn(),
  installBrowserRuntime: vi.fn(),
  removeBrowserRuntime: vi.fn(),
}))
vi.mock('@/api/browser', () => api)

const installed: BrowserRuntime = { supported: true, installed: true, usable: true, version: '1.0', offered: '1.0' }
const missing: BrowserRuntime = { supported: true, installed: false, usable: false, offered: '1.0' }

beforeEach(() => {
  vi.resetAllMocks()
  vi.useFakeTimers()
})
afterEach(() => vi.useRealTimers())

it('checks availability again when a pane returns to Browser and rejects touch viewers', async () => {
  api.getBrowserRuntime.mockResolvedValue(installed)
  const { result, rerender } = renderHook(({ touch, enabled }) => useBrowserRuntime(touch, enabled), {
    initialProps: { touch: false, enabled: false },
  })
  expect(api.getBrowserRuntime).not.toHaveBeenCalled()
  await act(async () => rerender({ touch: false, enabled: true }))
  expect(result.current.canBrowse).toBe(true)
  await act(async () => rerender({ touch: true, enabled: true }))
  expect(result.current.canBrowse).toBe(false)
  expect(result.current.runtime).toEqual(installed)
  await act(async () => rerender({ touch: false, enabled: false }))
  expect(result.current.runtime).toBeUndefined()
  api.getBrowserRuntime.mockResolvedValue(missing)
  await act(async () => rerender({ touch: false, enabled: true }))
  expect(result.current.canBrowse).toBe(false)
  expect(result.current.runtime).toEqual(missing)
})

it('updates availability once the install finishes, hides a pending removal, and recovers from a job error', async () => {
  const installing = { ...missing, job: { running: true, action: 'install' } }
  api.getBrowserRuntime.mockResolvedValue(missing)
  api.installBrowserRuntime.mockResolvedValue(installing)
  const { result } = renderHook(() => useBrowserRuntime(false))
  await act(async () => {})
  expect(result.current.canBrowse).toBe(false)

  api.getBrowserRuntime.mockResolvedValue(installing)
  await act(() => result.current.install('1.0'))
  expect(api.installBrowserRuntime).toHaveBeenCalledWith('1.0')
  expect(result.current.runtime).toEqual(installing)
  api.getBrowserRuntime.mockResolvedValue(installed)
  await act(() => vi.advanceTimersByTimeAsync(1000))
  expect(result.current.canBrowse).toBe(true)

  const removing = { ...installed, job: { running: true, action: 'remove' } }
  api.getBrowserRuntime.mockResolvedValue(removing)
  api.removeBrowserRuntime.mockResolvedValue(removing)
  await act(() => result.current.remove())
  expect(result.current.canBrowse).toBe(false)
  const failed = { ...installed, job: { running: false, action: 'remove', error: 'Could not remove Chromium.' } }
  api.getBrowserRuntime.mockResolvedValue(failed)
  await act(() => vi.advanceTimersByTimeAsync(1000))
  expect(result.current.canBrowse).toBe(true)
  expect(result.current.runtime?.job?.error).toBe('Could not remove Chromium.')
})

it('clears stale availability when the daemon cannot answer', async () => {
  api.getBrowserRuntime.mockResolvedValue(installed)
  const { result } = renderHook(() => useBrowserRuntime(false))
  await act(async () => {})
  expect(result.current.canBrowse).toBe(true)
  api.getBrowserRuntime.mockRejectedValue(new Error('Offline'))
  await act(() => vi.advanceTimersByTimeAsync(5000))
  expect(result.current.runtime).toBeNull()
  expect(result.current.canBrowse).toBe(false)
})
