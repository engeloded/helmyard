import { registerSW } from 'virtual:pwa-register'

// Only the tab where the user accepts the update should reload.
export type UpdateSW = () => void
type NeedRefreshListener = (updateSW: UpdateSW) => void

// registerServiceWorker() runs once at app startup in src/main.tsx, BEFORE the
// React tree mounts — so it cannot call a React toast directly. This
// module-level pub-sub bridges that pre-React registration to the post-mount
// consumer (useSwUpdatePrompt, called from RootLayout once the Toast/ShellContext
// are available). `pendingUpdateSW` covers the race where onNeedRefresh fires
// before any listener has subscribed yet: the next onNeedRefresh subscriber
// receives it immediately instead of missing the notification.
let listeners: NeedRefreshListener[] = []
let pendingUpdateSW: UpdateSW | null = null
let registration: ServiceWorkerRegistration | undefined

/** Asks the daemon for a newer version. The browser does so only on a navigation, and an open
 *  app may have none for days. A version it finds arrives through onNeedRefresh. */
export function checkForUpdate(): void {
  registration?.update().catch((error: unknown) => {
    console.debug('The check for an update failed; the next one tries again.', error)
  })
}

export function onNeedRefresh(listener: NeedRefreshListener): () => void {
  listeners = [...listeners, listener]
  if (pendingUpdateSW) {
    listener(pendingUpdateSW)
  }
  return () => {
    listeners = listeners.filter((l) => l !== listener)
  }
}

/** Calls back when the user tapped an alert about the page that is already open. */
export function onAlertOpened(open: (url: string) => void): void {
  navigator.serviceWorker?.addEventListener('message', (event: MessageEvent<{ type?: string; url?: string } | null>) => {
    if (event.data?.type === 'OPEN' && event.data.url) open(event.data.url)
  })
}

/** Answers the service worker, which asks its windows whether one shows a page in a pane. */
export function onAlertAsked(isShown: (url: string) => boolean): () => void {
  const onMessage = (event: MessageEvent<{ type?: string; url?: string } | null>) => {
    if (event.data?.type === 'SHOWS' && event.data.url) event.ports[0]?.postMessage(isShown(event.data.url))
  }
  navigator.serviceWorker?.addEventListener('message', onMessage)
  return () => navigator.serviceWorker?.removeEventListener('message', onMessage)
}

// Wrap the SW registration in a named, testable function rather than calling
// it inline in main.tsx. `immediate: true` registers on import (the
// vite-plugin-pwa contract). `onNeedRefresh` fires once a new worker has
// installed and is waiting (registerType:'prompt' in pwaConfig.ts is what
// makes this callback fire at all — see pwaConfig.ts for why 'autoUpdate'
// never called it) — we fan it out to every onNeedRefresh subscriber above
// rather than acting on it here, so the actual UI (a Toast) stays a React
// concern.
export function registerServiceWorker(): void {
  const activate = registerSW({
    immediate: true,
    // Workbox decides whether a controller change is an update from the
    // controller at startup. The first tab can gain a controller later.
    onNeedReload() {},
    onRegisteredSW(_url, registered) {
      registration = registered
    },
    onNeedRefresh() {
      pendingUpdateSW = updateSW
      listeners.forEach((listener) => listener(updateSW))
    },
  })

  function updateSW(): void {
    if (!pendingUpdateSW) return
    pendingUpdateSW = null
    const workers = navigator.serviceWorker
    const waiting = registration?.waiting
    const active = registration?.active
    const target = waiting ?? (active?.state === 'activating' && active !== workers.controller ? active : null)
    if (!target) {
      // Another tab may have activated the update while this prompt was open.
      window.location.reload()
      return
    }

    const reload = () => {
      workers.removeEventListener('controllerchange', reload)
      target.removeEventListener('statechange', onStateChange)
      window.location.reload()
    }
    const onStateChange = () => {
      // A hard-refreshed document can stay uncontrolled even after activation.
      if (target.state === 'activated' && !workers.controller) reload()
    }
    workers.addEventListener('controllerchange', reload)
    target.addEventListener('statechange', onStateChange)
    onStateChange()
    if (waiting) void activate()
  }
}
