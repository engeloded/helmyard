/// <reference lib="webworker" />

// The service worker: it keeps the app's files for offline use and shows push messages. It keeps
// no answer of the API, which would leave session data on disk after a logout.

import { precacheAndRoute } from 'workbox-precaching'
import { clientsClaim } from 'workbox-core'

declare const self: ServiceWorkerGlobalScope

// The list of files is put in at build time by vite-plugin-pwa.
precacheAndRoute(self.__WB_MANIFEST)

// clientsClaim(): once THIS worker activates, it takes control of every open
// client immediately rather than waiting for the next navigation. This says
// nothing about WHEN activation happens — that is gated entirely by the
// SKIP_WAITING message handler below. pwaConfig.ts uses registerType:'prompt',
// so a new worker installs and sits WAITING until the user clicks "Reload" on
// the update Toast (src/lib/useSwUpdatePrompt.ts), which calls updateSW()
// → posts SKIP_WAITING here → self.skipWaiting() → activate → clientsClaim
// hands it control. Never call self.skipWaiting() unconditionally at install
// time — that would activate (and, via clientsClaim, take over) an update
// mid-session with no user action, exactly the silent shell-swap this session
// forbids.
self.addEventListener('message', (event) => {
  if (event.data && event.data.type === 'SKIP_WAITING') {
    void self.skipWaiting()
  }
})
clientsClaim()

// --- Web push ---
//
// Without a handler the browser wakes the worker and shows nothing. `deep_link` is the page a click
// opens; the tag makes a new question of a session replace its earlier one.

interface PushPayload {
  title: string
  body: string
  edge?: string
  ledger_id?: string
  session_id?: string
  /** What it tells of where that is no session, so that one does not replace another. */
  tag?: string
  deep_link?: string
  urgency?: string
  timestamp?: string
}

self.addEventListener('push', (event: PushEvent) => {
  let payload: PushPayload
  try {
    payload = event.data ? (event.data.json() as PushPayload) : { title: 'SessionBay', body: '' }
  } catch {
    // The daemon always sends JSON; a non-JSON body is a protocol drift — fall
    // back to a bare title so the push is still visible (rather than dropped).
    payload = { title: 'SessionBay', body: event.data ? event.data.text() : '' }
  }
  const title = payload.title || 'SessionBay'
  // The tag deduplicates per session: a new question for the same session replaces
  // the original needs-you ping rather than stacking beside it. Falls back to
  // the edge when no session identity is present (so different edges still
  // render separately). A tag of the daemon's goes first: two new devices are two.
  const tag = payload.tag || payload.ledger_id || payload.session_id || payload.edge || 'SessionBay'
  // The standard TS DOM lib's NotificationOptions type omits a few Web
  // Notification properties the SW uses (renotify is part of the Web
  // Notifications spec — the tag + renotify pair is how a new question replaces
  // AND re-alerts). Cast through a wider type so the SW compiles under the
  // app's DOM lib without weakening the runtime contract.
  const options = {
    body: payload.body,
    // data.url is what notificationclick opens. The daemon's deep_link is the
    // authoritative route; fall back to the root so a click is never a no-op.
    data: { url: payload.deep_link || '/' },
    tag,
    // renotify: true keeps the user's attention on a new question (the tag is the
    // same but the device still nudges). requireInteraction pins needs-human
    // pings until the user acts on them.
    renotify: true,
    requireInteraction: payload.edge === 'needs_human',
    badge: '/icons/icon-192.png',
    icon: '/icons/icon-512.png',
  } as NotificationOptions & { renotify?: boolean }
  event.waitUntil(self.registration.showNotification(title, options))
})

/** A page that does not answer is busy, or older than the question. */
const ANSWER_MS = 300

/** The window that has the page in one of its panes. */
async function windowShowing(windows: readonly WindowClient[], url: string): Promise<WindowClient | undefined> {
  const answers = await Promise.all(
    windows.map(
      (client) =>
        new Promise<boolean>((resolve) => {
          const { port1, port2 } = new MessageChannel()
          const done = (shown: boolean) => {
            clearTimeout(timer)
            port1.close()
            resolve(shown)
          }
          const timer = setTimeout(() => done(false), ANSWER_MS)
          port1.onmessage = (event) => done(event.data === true)
          client.postMessage({ type: 'SHOWS', url }, [port2])
        }),
    ),
  )
  return windows.find((_, i) => answers[i])
}

// notificationclick: focus an existing window already on the deep_link if one
// exists (avoid opening a duplicate tab), otherwise open the deep_link in a new
// window. Then close the notification (the platform-default on click is to
// keep it visible; closing matches the user's expectation for a "handled"
// ping).
self.addEventListener('notificationclick', (event: NotificationEvent) => {
  const targetUrl: string = (event.notification.data && event.notification.data.url) || '/'
  event.notification.close()
  event.waitUntil(
    (async () => {
      const found = await self.clients.matchAll({
        type: 'window',
        includeUncontrolled: true,
      })
      // The panes of a window are clients too, and only their window can go to one.
      const allClients = found.filter((client) => client.frameType !== 'nested')
      // Focus an existing window already showing the target URL (or the app
      // root) so a click does not spawn a redundant tab. A same-origin check
      // is implicit — clients.matchAll returns only SW-controlled clients.
      for (const client of allClients) {
        const clientUrl = client.url || ''
        if (clientUrl.includes(targetUrl.split('?')[0]) || targetUrl === '/') {
          if ('focus' in client && typeof client.focus === 'function') {
            try {
              await client.focus()
              // The page goes there itself, so that nothing typed in it is lost.
              if (targetUrl.includes('?')) client.postMessage({ type: 'OPEN', url: targetUrl })
              return
            } catch {
              // focus can throw on some browsers; fall through to openWindow.
            }
          }
        }
      }
      if (allClients.length < found.length) {
        const window = await windowShowing(allClients, targetUrl)
        if (window) {
          try {
            await window.focus()
            window.postMessage({ type: 'OPEN', url: targetUrl })
            return
          } catch {
            // As above.
          }
        }
      }
      // No existing window on the target — open one.
      try {
        await self.clients.openWindow(targetUrl)
      } catch {
        // openWindow can fail when the SW has no window control (rare); the
        // click is a no-op rather than an error surface.
      }
    })(),
  )
})
