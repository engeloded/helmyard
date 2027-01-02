import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

// The SW imports workbox-*; mock each to a no-op surface so the module
// evaluates without hitting the real Workbox runtime (which only exists in
// a real SW context).
vi.mock('workbox-precaching', () => ({
  precacheAndRoute: vi.fn(),
}))
vi.mock('workbox-core', () => ({
  clientsClaim: vi.fn(),
}))

// sw.test.ts exercises the service worker's push + notificationclick handlers.
// The daemon's Web-Push transport (transport_webpush.go) sends a JSON payload
// { title, body, edge, feature, ledger_id, session_id, deep_link, ... }; the
// SW must call showNotification(title, { body, data: { url: deep_link }, tag })
// so the push is VISIBLE with the tab closed (the G13 cross-device contract),
// and notificationclick must focus/open the deep_link.
//
// The SW source (src/sw.ts) imports workbox-* + uses self.addEventListener, so
// the test imports the SW module inside a fake ServiceWorkerGlobalScope (the
// mockSelf below) and dispatches synthetic push + notificationclick events.
// This is a unit-level assertion of the handlers; the full SW build is
// verified by `npm run build` (injectManifest emits dist/sw.js).

// The push payload shape mirrors transport_webpush.go's webPushPayload map.
interface PushPayload {
  title: string
  body: string
  edge?: string
  ledger_id?: string
  session_id?: string
  deep_link?: string
  urgency?: string
  timestamp?: string
}

interface FakeNotificationOptions {
  body?: string
  data?: { url?: string } | null
  tag?: string
  renotify?: boolean
  requireInteraction?: boolean
  badge?: string
  icon?: string
}

interface FakeNotification {
  title: string
  // Real Notifications expose `data` at the top level (copied from the
  // showNotification options at creation). The notificationclick handler
  // reads event.notification.data.url, so the fake mirrors that shape.
  data: { url?: string } | null
  options: FakeNotificationOptions
  close: () => void
}

interface PushEventLike {
  data: { json: () => PushPayload; text: () => string } | null
  waitUntil: (p: Promise<unknown>) => void
}

interface NotificationEventLike {
  notification: FakeNotification
  waitUntil: (p: Promise<unknown>) => void
}

// fakeSelf captures addEventListener registrations + serves as the
// registration/showNotification/openWindow surface. It is reset per test.
function createFakeSelf() {
  const handlers: Record<string, ((ev: unknown) => void) | undefined> = {}
  const shown: FakeNotification[] = []
  const opened: string[] = []
  const focused: boolean[] = []
  const theSelf = {
    __WB_MANIFEST: [],
    __shown: shown,
    __opened: opened,
    __focused: focused,
    skipWaiting: vi.fn(async () => undefined),
    addEventListener: vi.fn((type: string, handler: (ev: unknown) => void) => {
      handlers[type] = handler
    }),
    registration: {
      showNotification: vi.fn((title: string, options: FakeNotificationOptions) => {
        shown.push({ title, data: options.data ?? null, options, close: vi.fn() })
      }),
    },
    clients: {
      matchAll: vi.fn(async () => [] as FakeClient[]),
      openWindow: vi.fn(async (url: string) => {
        opened.push(url)
        return {} as WindowClient
      }),
    },
    __dispatch: (type: string, ev: unknown) => {
      const h = handlers[type]
      if (!h) throw new Error(`no handler registered for '${type}'`)
      h(ev)
    },
    __buildNotification: (title: string, options: FakeNotificationOptions): FakeNotification => ({
      title,
      data: options.data ?? null,
      options,
      close: vi.fn(),
    }),
  }
  type FakeClient = { url: string; focus: () => Promise<unknown> }
  return theSelf
}

// Fetch a fresh module path so each test gets a clean fakeSelf + handler
// registration. vi.resetModules between tests ensures src/sw.ts re-evaluates
// against the new global.
async function importSwWithFakeGlobal(fakeSelf: ReturnType<typeof createFakeSelf>) {
  vi.stubGlobal('self', fakeSelf)
  const mod = await import('../sw')
  return mod
}

describe('service worker push + notificationclick handlers', () => {
  beforeEach(() => {
    vi.resetModules()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('registers push + notificationclick listeners on import', async () => {
    const fakeSelf = createFakeSelf()
    await importSwWithFakeGlobal(fakeSelf)
    const types = fakeSelf.addEventListener.mock.calls.map((c) => c[0])
    expect(types).toContain('push')
    expect(types).toContain('notificationclick')
  })

  it('registers no runtime cache: no answer of the API is kept', () => {
    const source = readFileSync(resolve(process.cwd(), 'src/sw.ts'), 'utf8')
    expect(source).not.toMatch(/registerRoute|workbox-(routing|strategies)|caches\.(open|match)/)
  })

  it('showNotification is called with title + body + deep_link on a push event', async () => {
    const fakeSelf = createFakeSelf()
    await importSwWithFakeGlobal(fakeSelf)
    const payload: PushPayload = {
      title: 'SessionBay: needs you',
      body: '[PROJ-1] approve the ship?',
      edge: 'needs_human',
      ledger_id: 'row-42',
      session_id: 'sid-agent-uuid',
      deep_link: '/sessions/row-42',
      urgency: 'high',
      timestamp: '2026-07-06T23:00:00Z',
    }
    let waitResolved = false
    const ev: PushEventLike = {
      data: { json: () => payload, text: () => JSON.stringify(payload) },
      waitUntil: () => {
        waitResolved = true
      },
    }
    fakeSelf.__dispatch('push', ev)
    // waitUntil was called (the handler defers to the SW lifecycle).
    expect(waitResolved).toBe(true)
    // showNotification fired exactly once with the payload's title + body.
    expect(fakeSelf.registration.showNotification).toHaveBeenCalledTimes(1)
    const [title, options] = fakeSelf.registration.showNotification.mock.calls[0] as [
      string,
      FakeNotificationOptions,
    ]
    expect(title).toBe('SessionBay: needs you')
    expect(options.body).toBe('[PROJ-1] approve the ship?')
    // The deep_link is threaded into notification.data.url (notificationclick opens it).
    expect(options.data?.url).toBe('/sessions/row-42')
    // The tag deduplicates per session (ledger_id wins over session_id).
    expect(options.tag).toBe('row-42')
    // needs_human pins the notification until the user acts.
    expect(options.requireInteraction).toBe(true)
  })

  it('keeps the pop-ups of pull requests apart, and lets them go by themselves', async () => {
    const fakeSelf = createFakeSelf()
    await importSwWithFakeGlobal(fakeSelf)
    const payload = { title: 'Checks failed', body: 'x', edge: 'pull', tag: 'PR_abc', ledger_id: '', deep_link: '/pulls?pr=PR_abc' }
    fakeSelf.__dispatch('push', { data: { json: () => payload, text: () => '' }, waitUntil: () => {} })
    const [, options] = fakeSelf.registration.showNotification.mock.calls[0] as [string, FakeNotificationOptions]
    expect(options.tag).toBe('PR_abc')
    expect(options.requireInteraction).toBe(false)
    expect(options.data?.url).toBe('/pulls?pr=PR_abc')
  })

  it('falls back to the root url when the payload carries no deep_link', async () => {
    const fakeSelf = createFakeSelf()
    await importSwWithFakeGlobal(fakeSelf)
    const payload: PushPayload = {
      title: 'SessionBay',
      body: 'a identity-less event',
      edge: 'needs_human',
    }
    const ev: PushEventLike = {
      data: { json: () => payload, text: () => JSON.stringify(payload) },
      waitUntil: () => {},
    }
    fakeSelf.__dispatch('push', ev)
    const [, options] = fakeSelf.registration.showNotification.mock.calls[0] as [
      string,
      FakeNotificationOptions,
    ]
    expect(options.data?.url).toBe('/')
  })

  it('showNotification still fires on a non-JSON payload (visible, not dropped)', async () => {
    const fakeSelf = createFakeSelf()
    await importSwWithFakeGlobal(fakeSelf)
    const ev: PushEventLike = {
      data: { json: () => JSON.parse('not-json'), text: () => 'plain-text-body' },
      waitUntil: () => {},
    }
    // The handler catches the JSON parse error and falls back to a bare
    // title + the text body so the push is still VISIBLE (never silently
    // dropped — the G13 contract is "the user always sees the ping").
    expect(() => fakeSelf.__dispatch('push', ev)).not.toThrow()
    expect(fakeSelf.registration.showNotification).toHaveBeenCalledTimes(1)
    const [title, options] = fakeSelf.registration.showNotification.mock.calls[0] as [
      string,
      FakeNotificationOptions,
    ]
    expect(title).toBe('SessionBay')
    expect(options.body).toBe('plain-text-body')
  })

  it('notificationclick opens the deep_link when no existing window matches', async () => {
    const fakeSelf = createFakeSelf()
    await importSwWithFakeGlobal(fakeSelf)
    const notif = fakeSelf.__buildNotification('SessionBay: needs you', {
      body: 'approve?',
      data: { url: '/sessions/row-99' },
      tag: 'row-99',
    })
    // Capture the promise the handler passes to waitUntil so the test can
    // await the async body (focus-existing-or-openWindow) before asserting.
    let waitPromise: Promise<unknown> | null = null
    const ev: NotificationEventLike = {
      notification: notif,
      waitUntil: (p: Promise<unknown>) => {
        waitPromise = p
      },
    }
    fakeSelf.__dispatch('notificationclick', ev)
    expect(waitPromise).not.toBeNull()
    await waitPromise
    expect(notif.close).toHaveBeenCalled()
    expect(fakeSelf.__opened).toContain('/sessions/row-99')
  })

  it('notificationclick focuses an existing window already on the deep_link', async () => {
    const fakeSelf = createFakeSelf()
    // Pre-seed clients.matchAll with a window already showing the target URL.
    const focusSpy = vi.fn(async () => ({}))
    fakeSelf.clients.matchAll = vi.fn(async () => [
      { url: 'http://localhost/sessions/row-99', focus: focusSpy } as unknown as WindowClient,
    ])
    await importSwWithFakeGlobal(fakeSelf)
    const notif = fakeSelf.__buildNotification('SessionBay: needs you', {
      body: 'approve?',
      data: { url: '/sessions/row-99' },
      tag: 'row-99',
    })
    let waitPromise: Promise<unknown> | null = null
    const ev: NotificationEventLike = {
      notification: notif,
      waitUntil: (p: Promise<unknown>) => {
        waitPromise = p
      },
    }
    fakeSelf.__dispatch('notificationclick', ev)
    await waitPromise
    // The existing window was focused (not a new one opened).
    expect(focusSpy).toHaveBeenCalled()
    expect(fakeSelf.__opened).toHaveLength(0)
  })

  it('notificationclick tells the page that is already open to go to Chat', async () => {
    const fakeSelf = createFakeSelf()
    // Pre-seed clients.matchAll with a window already showing the target URL.
    const focusSpy = vi.fn(async () => ({}))
    const postMessage = vi.fn()
    fakeSelf.clients.matchAll = vi.fn(async () => [
      { url: 'http://localhost/sessions/row-99', focus: focusSpy, postMessage } as unknown as WindowClient,
    ])
    await importSwWithFakeGlobal(fakeSelf)
    const notif = fakeSelf.__buildNotification('SessionBay: needs you', {
      body: 'approve?',
      data: { url: '/sessions/row-99?view=chat' },
      tag: 'row-99',
    })
    let waitPromise: Promise<unknown> | null = null
    const ev: NotificationEventLike = {
      notification: notif,
      waitUntil: (p: Promise<unknown>) => {
        waitPromise = p
      },
    }
    fakeSelf.__dispatch('notificationclick', ev)
    await waitPromise
    // The existing window was focused (not a new one opened).
    expect(focusSpy).toHaveBeenCalled()
    expect(fakeSelf.__opened).toHaveLength(0)
    expect(postMessage).toHaveBeenCalledExactlyOnceWith({ type: 'OPEN', url: '/sessions/row-99?view=chat' })
  })

  it('notificationclick falls back to openWindow when no client URL matches', async () => {
    const fakeSelf = createFakeSelf()
    fakeSelf.clients.matchAll = vi.fn(async () => [
      { url: 'http://localhost/sessions/other', focus: vi.fn(async () => ({})) } as unknown as WindowClient,
    ])
    await importSwWithFakeGlobal(fakeSelf)
    const notif = fakeSelf.__buildNotification('SessionBay: needs you', {
      body: 'approve?',
      data: { url: '/sessions/row-77' },
      tag: 'row-77',
    })
    let waitPromise: Promise<unknown> | null = null
    const ev: NotificationEventLike = {
      notification: notif,
      waitUntil: (p: Promise<unknown>) => {
        waitPromise = p
      },
    }
    fakeSelf.__dispatch('notificationclick', ev)
    await waitPromise
    // No existing window matched → openWindow was called with the deep_link.
    expect(fakeSelf.__opened).toContain('/sessions/row-77')
  })

  describe('with panes, which are clients of their own', () => {
    const click = async (clients: object[], url: string) => {
      const fakeSelf = createFakeSelf()
      fakeSelf.clients.matchAll = vi.fn(async () => clients as WindowClient[])
      await importSwWithFakeGlobal(fakeSelf)
      let done: Promise<unknown> = Promise.resolve()
      fakeSelf.__dispatch('notificationclick', {
        notification: fakeSelf.__buildNotification('SessionBay', { data: { url } }),
        waitUntil: (p: Promise<unknown>) => {
          done = p
        },
      })
      await done
      return fakeSelf.__opened
    }
    /** A window that says whether it has the page in a pane. */
    const windowWith = (shows: boolean | null) => ({
      url: 'http://localhost/', frameType: 'top-level', focus: vi.fn(async () => ({})),
      postMessage: vi.fn((_message: object, ports?: MessagePort[]) => {
        if (shows !== null) ports?.[0]?.postMessage(shows)
      }),
    })
    const pane = () => ({ url: 'http://localhost/sessions/row-9', frameType: 'nested', focus: vi.fn(), postMessage: vi.fn() })

    it('has the window that shows the page go to its pane', async () => {
      const [other, mine, nested] = [windowWith(false), windowWith(true), pane()]
      expect(await click([nested, other, mine], '/sessions/row-9')).toEqual([])
      expect(nested.focus).not.toHaveBeenCalled()
      expect(other.focus).not.toHaveBeenCalled()
      expect(mine.focus).toHaveBeenCalledTimes(1)
      expect(mine.postMessage).toHaveBeenLastCalledWith({ type: 'OPEN', url: '/sessions/row-9' })
    })

    it('opens a window when none has it, or none answers', async () => {
      expect(await click([pane(), windowWith(false)], '/sessions/row-9')).toContain('/sessions/row-9')
      vi.resetModules()
      expect(await click([pane(), windowWith(null)], '/sessions/row-9')).toContain('/sessions/row-9')
    })
  })

  it('gives each new device its own notification, by the tag that the daemon names', async () => {
    const fakeSelf = createFakeSelf()
    await importSwWithFakeGlobal(fakeSelf)
    for (const id of ['a', 'b']) {
      const payload = { title: 'A new device logged in', body: '', edge: 'new_device', ledger_id: '', session_id: '', deep_link: '/settings/remote', tag: `device|${id}` }
      fakeSelf.__dispatch('push', { data: { json: () => payload, text: () => '' }, waitUntil: () => {} })
    }
    expect(fakeSelf.__shown.map((one) => one.options.tag)).toEqual(['device|a', 'device|b'])
    expect(fakeSelf.__shown[0].data?.url).toBe('/settings/remote')
    expect(fakeSelf.__shown[0].options.requireInteraction).toBe(false)
  })
})
