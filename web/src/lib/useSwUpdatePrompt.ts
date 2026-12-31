import { useEffect } from 'react'
import { checkForUpdate, onNeedRefresh, type UpdateSW } from '@/pwa/registerSW'
import type { ToastFn } from '@/routes/shellContext'

export const SW_UPDATE_OFFER = 'sw-update'

// Surfaces "a new version is ready" as a user-initiated Toast action — never
// automatically. Called once from RootLayout (the one place that owns both the
// Toast primitive via useToast and the ShellContext toast fn every page reads).
// See src/pwa/registerSW.ts for the pre-React → post-mount bridge this
// subscribes to, and src/sw.ts for the SKIP_WAITING handler updateSW(true)
// posts to. Reusing the existing Toast/ToastAction primitives — no parallel
// banner or registration mechanism.
//
// A deploy restarts the daemon under the pages that are open, so the app looks for a new version
// whenever the connection comes back (`reconnects` goes up) and whenever it is shown again.
export function useSwUpdatePrompt(toast: ToastFn, reconnects: number): void {
  useEffect(() => {
    if (reconnects > 0) checkForUpdate()
  }, [reconnects])

  useEffect(() => {
    const onVisibilityChange = () => {
      if (!document.hidden) checkForUpdate()
    }
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => document.removeEventListener('visibilitychange', onVisibilityChange)
  }, [])

  useEffect(() => {
    return onNeedRefresh((updateSW: UpdateSW) => {
      toast({
        // The registration tells of one new version twice, and a later deploy tells again.
        key: SW_UPDATE_OFFER,
        title: 'Reload for the new version',
        description: 'A new version of Helmyard is ready.',
        // sticky: the user might not notice a 5s toast the moment it appears —
        // the update stays available (the waiting worker doesn't go away) so
        // the prompt should too, until the user acts or dismisses it.
        sticky: true,
        action: {
          label: 'Reload',
          onClick: () => {
            void updateSW(true)
          },
        },
      })
    })
  }, [toast])
}
