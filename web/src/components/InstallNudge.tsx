import { useRouterState } from '@tanstack/react-router'
import { Download } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { installSteps, runsInstalled } from '@/lib/installHelp'
import type { InstallPromptState } from '@/lib/useInstallPrompt'

const STORAGE_KEY = 'helmyard-install-nudge-dismissed'

// Recommends installing to a browser tab, until "Not now". It takes its own line under the header,
// so it covers nothing, and it stays away from the pages that need the whole height for a terminal,
// a chat or the editor, and from the setup, which has questions of its own.
export function InstallNudge({ available, onInstall }: InstallPromptState) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const [hidden, setHidden] = useState(() => runsInstalled() || window.localStorage.getItem(STORAGE_KEY) === '1')

  useEffect(() => {
    const onInstalled = () => setHidden(true)
    window.addEventListener('appinstalled', onInstalled)
    return () => window.removeEventListener('appinstalled', onInstalled)
  }, [])

  const steps = installSteps(navigator.userAgent, navigator.maxTouchPoints, window.isSecureContext !== false)
  if (hidden || pathname.startsWith('/sessions/') || pathname === '/editor' || pathname === '/setup' || !(available || steps)) return null

  const dismiss = () => {
    window.localStorage.setItem(STORAGE_KEY, '1')
    setHidden(true)
  }
  // Whatever the answer to the browser's own question, ours has been asked.
  const install = () => void onInstall().finally(dismiss)

  return (
    <aside
      aria-label="Install Helmyard"
      className="relative z-10 mx-3 mb-1 flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 rounded-2xl border border-primary/25 bg-card/80 px-4 py-2 text-sm"
    >
      <Download aria-hidden className="h-4 w-4 shrink-0 text-primary" />
      <p className="min-w-0 flex-1 basis-48">
        <span className="font-medium">Install Helmyard</span>{' '}
        <span className="text-muted-foreground">{available ? 'to open it in a window of its own.' : steps}</span>
      </p>
      <div className="ml-auto flex items-center gap-1">
        <Button variant="ghost" size="sm" className="text-muted-foreground" onClick={dismiss}>
          Not now
        </Button>
        {available && (
          <Button variant="system" size="sm" onClick={install}>
            Install
          </Button>
        )}
      </div>
    </aside>
  )
}
