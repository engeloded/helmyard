import { describe, it, expect, vi, afterEach } from 'vitest'
import { renderHook, act, waitFor } from '@testing-library/react'
import { useInstallPrompt } from '../lib/useInstallPrompt'

// The shared install-prompt hook owns: the beforeinstallprompt listener, the
// deferred-prompt state, what follows a dismissal, and the
// click→prompt() gesture. Called ONCE in the shell so every render site
// (desktop button + mobile overflow row) reads the same state — the contract
// this test guards.

interface MockBIPEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

function fireBeforeInstallPrompt(outcome: 'accepted' | 'dismissed' = 'accepted'): MockBIPEvent {
  const evt = new Event('beforeinstallprompt') as MockBIPEvent
  evt.prompt = vi.fn(() => Promise.resolve())
  evt.userChoice = Promise.resolve({ outcome })
  window.dispatchEvent(evt)
  return evt
}

const toast = vi.fn()

describe('useInstallPrompt', () => {
  afterEach(() => {
    // What the browser offered outlives the components: an install ends it.
    act(() => void window.dispatchEvent(new Event('appinstalled')))
    vi.restoreAllMocks()
  })

  it('reports unavailable before beforeinstallprompt fires (iOS Safari posture)', () => {
    const { result } = renderHook(() => useInstallPrompt(toast))
    expect(result.current.available).toBe(false)
  })

  it('reports available after beforeinstallprompt fires', async () => {
    const { result } = renderHook(() => useInstallPrompt(toast))
    fireBeforeInstallPrompt()
    await waitFor(() => {
      expect(result.current.available).toBe(true)
    })
  })

  it('onInstall calls prompt() on the deferred event', async () => {
    const { result } = renderHook(() => useInstallPrompt(toast))
    const evt = fireBeforeInstallPrompt()
    await waitFor(() => expect(result.current.available).toBe(true))
    await act(async () => {
      await result.current.onInstall()
    })
    expect(evt.prompt).toHaveBeenCalledTimes(1)
  })

  it('clears availability after the user accepts the install', async () => {
    const { result } = renderHook(() => useInstallPrompt(toast))
    fireBeforeInstallPrompt()
    await waitFor(() => expect(result.current.available).toBe(true))
    await act(async () => {
      await result.current.onInstall()
    })
    expect(result.current.available).toBe(false)
  })

  it('keeps an offer that came before anything was mounted', () => {
    fireBeforeInstallPrompt()
    const { result } = renderHook(() => useInstallPrompt(toast))
    expect(result.current.available).toBe(true)
  })

  it('keeps the button after a "no", which then says to reload', async () => {
    const { result } = renderHook(() => useInstallPrompt(toast))
    const evt = await act(async () => fireBeforeInstallPrompt('dismissed'))
    await act(() => result.current.onInstall())
    expect(result.current.available).toBe(true)
    await act(() => result.current.onInstall())
    expect(evt.prompt).toHaveBeenCalledTimes(1)
    expect(toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'Reload to install' }))
  })
})
