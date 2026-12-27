import { useState, useEffect, useCallback, useRef } from 'react'
import {
  getPushKey,
  subscribePush,
  testPush,
  getConfig,
  unsubscribePush,
  getHealthz,
} from '../api/client'

// Bell Web-Push subscription hook. It gates on /healthz alerts.push,
// fetches the VAPID key, asks the browser service worker for a PushSubscription,
// then registers/unregisters that subscription with the daemon. Notification
// delivery still flows through the daemon notifier; this hook only
// owns browser subscription state and remains testable through injectable seams.

export type PushSubscriptionStatus =
  | 'unknown'
  | 'unsupported'
  | 'unsubscribed'
  | 'subscribed'
  | 'subscribing'
  | 'error'

export interface PushSubscriptionState {
  status: PushSubscriptionStatus
  /** A user-readable error message surfaced on the bell. Empty unless status
   *  === 'error'. */
  error: string
  /** Why push cannot be turned on here; empty otherwise. */
  reason: string
  /** Set when push is wanted and cannot be until the user does something about it. */
  obstacle?: 'blocked' | 'restart'
  /** True when the daemon reports alerts.push (the affordance is
   *  worth showing). False when unsupported OR the daemon has VAPID unset. */
  available: boolean
  /** Drive the browser's pushManager.subscribe + POST the result to the
   *  daemon. Idempotent — a second call when already subscribed is a no-op. */
  enable: () => Promise<void>
  /** Unsubscribe: browser pushManager.unsubscribe + DELETE on the daemon.
   *  Idempotent. */
  disable: () => Promise<void>
  /** Has the daemon send a test notification to this device. */
  test: () => Promise<void>
  /** Why the last alert to this device did not arrive; empty when it did. */
  lastError: string
  /** What came of the last test; empty before one. */
  sent: string
}

// base64UrlToUint8Array converts the VAPID public key (base64url-unpadded, the
// form the daemon serves) into the Uint8Array the PushManager.subscribe
// applicationServerKey argument expects. The Push API requires the raw bytes —
// passing the base64 string directly fails with an InvalidStateError. This is
// the canonical conversion the MDN Web Push docs use.
function base64UrlToUint8Array(base64Url: string): Uint8Array {
  // Pad to a multiple of 4 (base64url is unpadded; atob needs the padding).
  const padding = '='.repeat((4 - (base64Url.length % 4)) % 4)
  const base64 = (base64Url + padding).replace(/-/g, '+').replace(/_/g, '/')
  const raw = atob(base64)
  const arr = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) {
    arr[i] = raw.charCodeAt(i)
  }
  return arr
}

// BrowserSurface is the slice of the browser globals the hook needs. Defined
// as an interface (not the literal navigator) so a test can pass a fake. The
// production path constructs the default surface from `navigator` at call time
// inside the hook — never at module load (so SSR / non-browser JSDOM do not
// explode on import).
export interface BrowserSurface {
  serviceWorker: {
    ready: Promise<{
      pushManager: PushManager
    }>
  }
  pushManagerSupported: boolean
}

function defaultBrowserSurface(): BrowserSurface | null {
  if (typeof navigator === 'undefined') return null
  if (!('serviceWorker' in navigator)) return null
  if (typeof PushManager === 'undefined') return null
  return {
    serviceWorker: navigator.serviceWorker,
    pushManagerSupported: true,
  }
}

export interface UsePushSubscriptionOpts {
  /** Changing it asks again, as when the bell is opened. */
  look?: unknown
  /** Override the browser surface for tests. Production omits and the hook
   *  reads navigator. */
  surface?: BrowserSurface
  /** Override the /healthz probe for tests (production uses getHealthz). */
  getHealthzFn?: typeof getHealthz
  /** Override the GET /api/push/key for tests. */
  getPushKeyFn?: typeof getPushKey
  /** Override the POST /api/push/subscription for tests. */
  subscribeFn?: typeof subscribePush
  /** Override the DELETE /api/push/subscription for tests. */
  unsubscribeFn?: typeof unsubscribePush
  /** Override the GET /api/config for tests. */
  getConfigFn?: typeof getConfig
  /** Override the POST /api/push/test for tests. */
  testFn?: typeof testPush
}

const TURNED_OFF = 'Web push is turned off. Turn on Web push under Notifications in Settings, then Save and apply, which restarts the app.'
const RESTART = 'Web push is saved but not running yet: restart the app to apply it, with Apply in Settings.'
const BLOCKED =
  'Notifications are blocked for this site. In Chrome: the icon left of the address, Site settings, Notifications, Allow; then reload. On a Mac also allow them in System Settings → Notifications → Google Chrome, or the installed app.'

// isWaiting reports that the saved settings have push on and the running daemon does not yet.
async function isWaiting(read: typeof getConfig): Promise<boolean> {
  try {
    const file = await read()
    return file.restart.needed && file.settings?.alerts?.phone === true
  } catch {
    return false // then it is only off
  }
}

const isBlocked = () => typeof Notification !== 'undefined' && Notification.permission === 'denied'

// cannotSubscribe says why a browser without a push manager has none.
function cannotSubscribe(): string {
  return window.isSecureContext === false
    ? 'This page cannot turn on push: it is plain http from another machine. Open the app over https, or at localhost on its own machine.'
    : 'This browser cannot do web push. On an iPhone or iPad, add the app to the Home Screen first.'
}

export function usePushSubscription(opts: UsePushSubscriptionOpts = {}): PushSubscriptionState {
  // Kept, or every render would ask the daemon again.
  const [ownSurface] = useState(defaultBrowserSurface)
  const surface = opts.surface ?? ownSurface
  const [reason, setReason] = useState('')
  const [lastError, setLastError] = useState('')
  const [status, setStatus] = useState<PushSubscriptionStatus>('unknown')
  const [error, setError] = useState('')
  const mountedRef = useRef(true)

  // Resolve the initial posture: if the daemon reports alerts.push
  // AND the browser supports PushManager + SW, the status moves to
  // unsubscribed (the affordance shows). Otherwise it moves to unsupported
  // (the affordance hides). This runs once on mount.
  useEffect(() => {
    mountedRef.current = true
    let cancelled = false
    async function probe() {
      try {
        const h = await (opts.getHealthzFn ?? getHealthz)()
        if (cancelled) return
        if (!h.alerts?.push) {
          const waiting = await isWaiting(opts.getConfigFn ?? getConfig)
          if (cancelled) return
          setReason(waiting ? RESTART : TURNED_OFF)
          setStatus('unsupported')
          return
        }
        if (!surface) {
          setReason(cannotSubscribe())
          setStatus('unsupported')
          return
        }
        if (isBlocked()) {
          setReason(BLOCKED)
          setStatus('unsupported')
          return
        }
        setReason('')
        const reg = await surface.serviceWorker.ready
        const existing = await reg.pushManager.getSubscription()
        if (cancelled) return
        if (!existing) {
          setStatus('unsubscribed')
          return
        }
        const kept = await keepSubscription(existing, opts.getPushKeyFn ?? getPushKey, opts.subscribeFn ?? subscribePush)
        if (cancelled) return
        setLastError(kept ?? '')
        setStatus(kept === null ? 'unsubscribed' : 'subscribed')
      } catch {
        if (!cancelled) setStatus('unsupported')
      }
    }
    void probe()
    return () => {
      mountedRef.current = false
      cancelled = true
    }
  }, [opts.getHealthzFn, opts.getPushKeyFn, opts.subscribeFn, opts.getConfigFn, opts.look, surface])

  const enable = useCallback(async () => {
    if (!surface) {
      setStatus('unsupported')
      return
    }
    if (status === 'subscribed' || status === 'subscribing') return
    setStatus('subscribing')
    setError('')
    try {
      // Asked first and from the click itself: some browsers ask only then.
      if (typeof Notification !== 'undefined' && Notification.requestPermission) {
        const permission = await Notification.requestPermission()
        if (permission === 'denied') {
          setReason(BLOCKED)
          setStatus('unsupported')
          return
        }
        if (permission !== 'granted') {
          setError('The browser’s question was closed without an answer. Press Enable again.')
          setStatus('error')
          return
        }
      }
      const keyResp = await (opts.getPushKeyFn ?? getPushKey)()
      const reg = await surface.serviceWorker.ready
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        // The base64url→Uint8Array conversion yields a Uint8Array the TS lib
        // types as ArrayBufferLike-backed; cast to BufferSource so the
        // applicationServerKey signature (string | BufferSource) accepts it.
        // The runtime shape is correct (PushManager consumes any ArrayBufferView).
        applicationServerKey: base64UrlToUint8Array(keyResp.public_key) as BufferSource,
      })
      const failed = await (opts.subscribeFn ?? subscribePush)(requestOf(sub))
      if (!mountedRef.current) return
      setLastError(failed ?? '')
      setStatus('subscribed')
    } catch (e) {
      if (!mountedRef.current) return
      if (isBlocked()) {
        setReason(BLOCKED)
        setStatus('unsupported')
        return
      }
      setError('Push could not be turned on: ' + (e instanceof Error ? e.message : 'the browser refused'))
      setStatus('error')
    }
  }, [status, surface, opts.getPushKeyFn, opts.subscribeFn])

  const disable = useCallback(async () => {
    if (!surface) return
    if (status === 'unsubscribed' || status === 'subscribing') return
    setError('')
    try {
      const reg = await surface.serviceWorker.ready
      const sub = await reg.pushManager.getSubscription()
      let endpoint = ''
      if (sub) {
        endpoint = sub.endpoint
        await sub.unsubscribe()
      }
      if (endpoint) {
        await (opts.unsubscribeFn ?? unsubscribePush)({ endpoint })
      }
      if (!mountedRef.current) return
      setStatus('unsubscribed')
    } catch (e) {
      if (!mountedRef.current) return
      setError(e instanceof Error ? e.message : 'unsubscribe failed')
      setStatus('error')
    }
  }, [status, surface, opts.unsubscribeFn])

  const [sent, setSent] = useState('')
  const test = useCallback(async () => {
    if (!surface) return
    setError('')
    setSent('')
    try {
      const reg = await surface.serviceWorker.ready
      const sub = await reg.pushManager.getSubscription()
      await (opts.testFn ?? testPush)({ endpoint: sub?.endpoint ?? '' })
      if (!mountedRef.current) return
      setLastError('')
      setSent('Sent: the push service accepted it. It should show on this device within a few seconds.')
    } catch (e) {
      if (mountedRef.current) setError('The test was not sent: ' + (e instanceof Error ? e.message : 'no answer'))
    }
  }, [surface, opts.testFn])

  return {
    test,
    sent,
    lastError,
    status,
    error,
    reason,
    obstacle: reason === BLOCKED ? 'blocked' : reason === RESTART ? 'restart' : undefined,
    available: status !== 'unsupported' && status !== 'unknown',
    enable,
    disable,
  }
}

function requestOf(sub: PushSubscription) {
  return {
    endpoint: sub.endpoint,
    keys: { p256dh: arrayBufferToBase64Url(sub.getKey('p256dh')), auth: arrayBufferToBase64Url(sub.getKey('auth')) },
  }
}

// keepSubscription tells the daemon again of the subscription the browser holds: a logout ended
// the daemon's record of it. One made with another key would never be served, so it is dropped.
// Null means that the user has to enable push anew, else it is why the last alert failed.
async function keepSubscription(sub: PushSubscription, getKey: typeof getPushKey, subscribe: typeof subscribePush): Promise<string | null> {
  try {
    const { public_key } = await getKey()
    const madeWith = sub.options?.applicationServerKey
    if (madeWith && arrayBufferToBase64Url(madeWith) !== public_key) {
      await sub.unsubscribe()
      return null
    }
    return (await subscribe(requestOf(sub))) ?? ''
  } catch {
    return null
  }
}

// arrayBufferToBase64Url converts an ArrayBuffer (the form PushSubscription.
// getKey returns) to the base64url-unpadded string the daemon expects on the
// wire. The browser's btoa only takes a binary string, so the bytes are
// converted character-by-character first.
function arrayBufferToBase64Url(buf: ArrayBuffer | null): string {
  if (!buf) return ''
  const arr = new Uint8Array(buf)
  let binary = ''
  for (let i = 0; i < arr.length; i++) {
    binary += String.fromCharCode(arr[i])
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}
