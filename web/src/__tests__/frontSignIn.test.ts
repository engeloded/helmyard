import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearFrontSignIn, openFrontSignIn } from '../lib/frontSignIn'

const load = vi.fn()
beforeEach(() => {
  vi.useFakeTimers()
  sessionStorage.clear()
  load.mockReset()
  window.history.replaceState(null, '', '/settings/remote?a=b#c')
})
afterEach(() => vi.useRealTimers())

describe('the sign-in in front', () => {
  it('is reached at the same page, at an address that the service worker has not kept', () => {
    openFrontSignIn(load)
    expect(load).toHaveBeenCalledExactlyOnceWith(`${window.location.origin}/settings/remote?a=b&sign-in=1#c`)
  })

  it('is not opened again and again when it does not help', () => {
    openFrontSignIn(load)
    vi.advanceTimersByTime(59_000)
    openFrontSignIn(load)
    expect(load).toHaveBeenCalledOnce()
    vi.advanceTimersByTime(2000)
    openFrontSignIn(load)
    expect(load).toHaveBeenCalledTimes(2)
  })

  it('leaves no trace in the address', () => {
    window.history.replaceState(null, '', '/settings/remote?a=b&sign-in=1#c')
    clearFrontSignIn()
    expect(window.location.href).toBe(`${window.location.origin}/settings/remote?a=b#c`)
  })

  it('takes the whole window when a pane finds it, since such a sign-in is in no frame', async () => {
    const replace = vi.fn()
    const parent = { location: { href: `${window.location.origin}/sessions/one`, replace } }
    vi.resetModules()
    vi.doMock('../lib/workspace/pane', () => ({ IN_PANE: true }))
    vi.spyOn(window, 'parent', 'get').mockReturnValue(parent as unknown as Window)
    const inPane = await import('../lib/frontSignIn')
    inPane.openFrontSignIn()
    expect(replace).toHaveBeenCalledExactlyOnceWith(`${window.location.origin}/sessions/one?sign-in=1`)
    vi.doUnmock('../lib/workspace/pane')
    vi.restoreAllMocks()
  })
})
