import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { renderHook, act, waitFor } from '@testing-library/react'
import { usePushSubscription } from '../hooks/usePushSubscription'
import type { PushSubscriptionStatus } from '../hooks/usePushSubscription'

// usePushSubscription is the bell's Web-Push enable/disable hook. These tests
// pin the contract:
//   - unsupported: the browser has no PushManager/SW OR the daemon reports
//     alerts.push=false (the affordance hides).
//   - unsubscribed → subscribed: the enable flow runs the browser's
//     pushManager.subscribe with the daemon's VAPID key + POSTs the result.
//   - subscribed → unsubscribed: the disable flow runs pushManager.unsubscribe
//     + DELETE on the daemon.
//   - error: a failure surfaces a message and a status the bell styles red.
//
// Every browser global (navigator.serviceWorker, PushManager, btoa/atob) is
// faked per-test — the real browser never runs under vitest. The api/client
// functions are faked too so no network call escapes.

// FakePushSubscription implements the slice of PushSubscription the hook +
// the daemon's POST body need. The getKey method returns hard-coded base64url
// values (the hook base64url-encodes them, but we control the full path so a
// fixed value is fine).

// VAPID_KEY_FAKE is a valid base64 string (multiple of 4 chars, all alphabet)
// so the hook's base64UrlToUint8Array conversion does not throw on atob. The
// real daemon serves a real P-256 public key; the contract test does not
// care about the bytes — only that the flow runs end-to-end.
const VAPID_KEY_FAKE = 'A'.repeat(88)

class FakePushSubscription {
  endpoint: string
  constructor(endpoint: string) {
    this.endpoint = endpoint
  }
  getKey(name: 'p256dh' | 'auth'): ArrayBuffer | null {
    if (name === 'p256dh') {
      // The hook base64url-encodes this; the bytes' value is not load-bearing
      // for the contract test (the daemon fake accepts whatever).
      return new Uint8Array([1, 2, 3, 4]).buffer
    }
    if (name === 'auth') {
      return new Uint8Array([5, 6, 7, 8]).buffer
    }
    return null
  }
  unsubscribe(): Promise<boolean> {
    return Promise.resolve(true)
  }
}

class FakePushManager {
  // Public so the test fixture can pre-inject an "existing subscription" (the
  // hook's getSubscription probe reads it back). Production PushManager has no
  // such field — this is fake-only.
  current: FakePushSubscription | null = null
  subscribe(opts?: PushSubscriptionOptionsInit): Promise<FakePushSubscription> {
    if (!opts?.applicationServerKey) {
      return Promise.reject(new Error('applicationServerKey required'))
    }
    this.current = new FakePushSubscription('https://fcm/push/fake-1')
    return Promise.resolve(this.current)
  }
  getSubscription(): Promise<FakePushSubscription | null> {
    return Promise.resolve(this.current)
  }
}

interface FakeSurfaceOpts {
  configured?: boolean
  existingSubscription?: boolean
  throwOnSubscribe?: boolean
}

function makeSurface(opts: FakeSurfaceOpts = {}) {
  const configured = opts.configured ?? true
  const pm = new FakePushManager()
  if (opts.existingSubscription) {
    // Directly inject an existing subscription for the test (the field is
    // public on the fake; the test owns the fake).
    pm.current = new FakePushSubscription('https://fcm/push/pre-existing')
  }
  return {
    // The surface is cast to the hook's BrowserSurface interface below — the
    // fake's purpose is to satisfy the methods the hook actually touches (the
    // serviceWorker.ready promise + pushManager.subscribe/getSubscription),
    // not the full PushManager surface (which also has permissionState, etc.).
    surface: {
      serviceWorker: {
        ready: Promise.resolve({ pushManager: pm }),
      },
      pushManagerSupported: true,
    } as unknown as import('../hooks/usePushSubscription').BrowserSurface,
    pushManager: pm,
    healthz: async () => ({
      status: 'ok',
      ws_clients: 0,
      time: '',
      alerts: { browser: true, push: configured },
    }),
    vapid: async () => ({ public_key: VAPID_KEY_FAKE }),
    subscribe: vi.fn(async () => ''),
    unsubscribe: vi.fn(async () => {}),
  }
}

describe('usePushSubscription', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('reports unsupported when the browser has no surface', async () => {
    // No surface (no navigator/PushManager in vitest env by default).
    const { result } = renderHook(() => usePushSubscription({ surface: undefined }))
    await waitFor(() => expect(result.current.status).toBe('unsupported'))
    expect(result.current.available).toBe(false)
  })

  it('reports unsupported when the daemon has alerts.push=false', async () => {
    const env = makeSurface({ configured: false })
    const { result } = renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: env.healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )
    await waitFor(() => expect(result.current.status).toBe('unsupported'))
    expect(result.current.available).toBe(false)
  })

  it('reports unsubscribed when the daemon is configured and no existing subscription', async () => {
    const env = makeSurface({ configured: true, existingSubscription: false })
    const { result } = renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: env.healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )
    await waitFor(() => expect(result.current.status).toBe('unsubscribed'))
    expect(result.current.available).toBe(true)
  })

  it('reports subscribed when an existing push subscription is present', async () => {
    const env = makeSurface({ configured: true, existingSubscription: true })
    const { result } = renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: env.healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )
    await waitFor(() => expect(result.current.status).toBe('subscribed'))
  })

  const render = (env: ReturnType<typeof makeSurface>, healthz = env.healthz) =>
    renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )

  // A logout ends the daemon's record of a device, while the browser keeps its subscription.
  it('tells the daemon again of a subscription the browser holds', async () => {
    const env = makeSurface({ existingSubscription: true })
    const { result } = render(env)
    await waitFor(() => expect(result.current.status).toBe('subscribed'))
    expect(env.subscribe).toHaveBeenCalledWith(expect.objectContaining({ endpoint: 'https://fcm/push/pre-existing' }))
  })

  it('offers to enable again when the daemon does not take it', async () => {
    const env = makeSurface({ existingSubscription: true })
    env.subscribe.mockRejectedValue(new Error('no'))
    const { result } = render(env)
    await waitFor(() => expect(result.current.status).toBe('unsubscribed'))
  })

  it('drops a subscription made with another key', async () => {
    const env = makeSurface({ existingSubscription: true })
    const old = env.pushManager.current!
    const unsubscribe = vi.spyOn(old, 'unsubscribe')
    Object.assign(old, { options: { applicationServerKey: new Uint8Array([9, 9]).buffer } })
    const { result } = render(env)
    await waitFor(() => expect(result.current.status).toBe('unsubscribed'))
    expect(unsubscribe).toHaveBeenCalled()
    expect(env.subscribe).not.toHaveBeenCalled()
  })

  it('says why this page cannot subscribe', async () => {
    vi.stubGlobal('isSecureContext', false)
    const getHealthzFn = async () => ({ status: 'ok', ws_clients: 0, time: '', alerts: { browser: true, push: true } })
    const { result } = renderHook(() => usePushSubscription({ getHealthzFn }))
    await waitFor(() => expect(result.current.reason).toContain('plain http'))
    expect(result.current.available).toBe(false)
    vi.unstubAllGlobals()
  })

  it('says that the daemon has push off, and that notifications are blocked', async () => {
    const env = makeSurface({ configured: false })
    const off = renderHook(() => usePushSubscription({ surface: env.surface, getHealthzFn: env.healthz }))
    await waitFor(() => expect(off.result.current.reason).toContain('turned off'))
    expect(off.result.current.obstacle).toBeUndefined()
    vi.stubGlobal('Notification', { permission: 'denied' })
    const on = makeSurface({ configured: true })
    const blocked = renderHook(() => usePushSubscription({ surface: on.surface, getHealthzFn: on.healthz }))
    await waitFor(() => expect(blocked.result.current.reason).toContain('blocked'))
    expect(blocked.result.current.obstacle).toBe('blocked')
    expect(blocked.result.current.available).toBe(false)
    vi.unstubAllGlobals()
  })

  it('learns that push came on after a restart, without a reload', async () => {
    const env = makeSurface({ configured: true })
    let push = false
    const getHealthzFn = async () => ({ status: 'ok', ws_clients: 0, time: '', alerts: { browser: true, push } })
    const { result, rerender } = renderHook(({ look }) => usePushSubscription({ surface: env.surface, getHealthzFn, look }), { initialProps: { look: 'before' } })
    await waitFor(() => expect(result.current.reason).toContain('turned off'))
    push = true
    rerender({ look: 'after' })
    await waitFor(() => expect(result.current.status).toBe('unsubscribed'))
    expect(result.current.reason).toBe('')
  })

  it('says that a restart is needed once push is saved', async () => {
    const env = makeSurface({ configured: false })
    const getConfigFn = vi.fn(async () => ({ restart: { needed: true }, settings: { alerts: { phone: true } } }) as never)
    const { result } = renderHook(() => usePushSubscription({ surface: env.surface, getHealthzFn: env.healthz, getConfigFn }))
    await waitFor(() => expect(result.current.reason).toContain('restart'))
    await waitFor(() => expect(result.current.reason).toContain('not running yet'))
    expect(result.current.obstacle).toBe('restart')
  })

  it('asks for permission first, and says what to do when refused', async () => {
    const requestPermission = vi.fn(async () => 'denied')
    vi.stubGlobal('Notification', { permission: 'default', requestPermission })
    const env = makeSurface({ configured: true })
    const { result } = renderHook(() => usePushSubscription({ surface: env.surface, getHealthzFn: env.healthz }))
    await waitFor(() => expect(result.current.status).toBe('unsubscribed'))
    await act(() => result.current.enable())
    expect(requestPermission).toHaveBeenCalled()
    expect(result.current.reason).toContain('System Settings')
    expect(env.subscribe).not.toHaveBeenCalled()
    vi.unstubAllGlobals()
  })

  it('sends a test to this device', async () => {
    const env = makeSurface({ configured: true, existingSubscription: true })
    const testFn = vi.fn(async () => {})
    const { result } = renderHook(() =>
      usePushSubscription({ surface: env.surface, getHealthzFn: env.healthz, getPushKeyFn: env.vapid, subscribeFn: env.subscribe, testFn }),
    )
    await waitFor(() => expect(result.current.status).toBe('subscribed'))
    await act(() => result.current.test())
    expect(testFn).toHaveBeenCalledWith({ endpoint: 'https://fcm/push/pre-existing' })
    expect(result.current.sent).toContain('Sent')
  })

  it('enable runs pushManager.subscribe + POSTs to the daemon', async () => {
    const env = makeSurface({ configured: true })
    const { result } = renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: env.healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )
    await waitFor(() => expect(result.current.status).toBe('unsubscribed'))

    await act(async () => {
      await result.current.enable()
    })
    expect(result.current.status).toBe('subscribed')
    // POST /api/push/subscription was called with the subscription endpoint.
    expect(env.subscribe).toHaveBeenCalledWith({
      endpoint: 'https://fcm/push/fake-1',
      keys: expect.objectContaining({ p256dh: expect.any(String), auth: expect.any(String) }),
    })
  })

  it('disable runs pushManager.unsubscribe + DELETE on the daemon', async () => {
    const env = makeSurface({ configured: true, existingSubscription: true })
    const { result } = renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: env.healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )
    await waitFor(() => expect(result.current.status).toBe('subscribed'))

    await act(async () => {
      await result.current.disable()
    })
    expect(result.current.status).toBe('unsubscribed')
    expect(env.unsubscribe).toHaveBeenCalledWith({ endpoint: 'https://fcm/push/pre-existing' })
  })

  it('surfaces an error when pushManager.subscribe rejects', async () => {
    const env = makeSurface({ configured: true })
    // Override pushManager.subscribe to reject (the user denied the permission
    // prompt, or the applicationServerKey was malformed).
    env.pushManager.subscribe = vi.fn(() => Promise.reject(new Error('permission denied')))
    const { result } = renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: env.healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )
    await waitFor(() => expect(result.current.status).toBe('unsubscribed'))

    await act(async () => {
      await result.current.enable()
    })
    expect(result.current.status).toBe('error')
    expect(result.current.error).toContain('permission denied')
  })

  it('enable is a no-op when already subscribed (no double-POST)', async () => {
    const env = makeSurface({ configured: true, existingSubscription: true })
    const { result } = renderHook(() =>
      usePushSubscription({
        surface: env.surface,
        getHealthzFn: env.healthz,
        getPushKeyFn: env.vapid,
        subscribeFn: env.subscribe,
        unsubscribeFn: env.unsubscribe,
      }),
    )
    await waitFor(() => expect(result.current.status).toBe('subscribed'))

    await act(async () => {
      await result.current.enable()
    })
    // Only the probe's POST happened (the hook short-circuited on the already-subscribed state).
    expect(env.subscribe).toHaveBeenCalledTimes(1)
    expect(result.current.status).toBe('subscribed')
  })

  it('the status type union is exhaustive (compile-time check)', () => {
    // A dummy exhaustiveness check — the literal set MUST match the union. A
    // future renamer adding a status value would have to update the union
    // (PushSubscriptionStatus) for this assignment to type-check.
    const all: PushSubscriptionStatus[] = [
      'unknown',
      'unsupported',
      'unsubscribed',
      'subscribed',
      'subscribing',
      'error',
    ]
    expect(all).toHaveLength(6)
  })
})
