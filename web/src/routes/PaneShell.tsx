import { Outlet, useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'
import { Cove } from '@/components/Cove'
import { DaemonDownOverlay } from '@/components/DaemonDownOverlay'
import { Toaster } from '@/components/Toaster'
import { ToastProvider } from '@/components/ui/toast'
import { PaneBar } from '@/components/workspace/PaneBar'
import { useDaemonLiveness } from '@/hooks/useDaemonLiveness'
import { useBrowserRuntime } from '@/hooks/useBrowserRuntime'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { useFleet } from '@/hooks/useFleet'
import { usePane } from '@/hooks/usePane'
import { useSessionsDerived } from '@/hooks/useSessionsDerived'
import { useToast } from '@/hooks/useToast'
import { moorings } from '@/lib/moorings'
import { isAsked } from '@/lib/isAsked'
import { setPalette } from '@/lib/palette'
import { opensPalette } from '@/lib/shortcut'
import { askWindow } from '@/lib/workspace/ask'
import { cn } from '@/lib/utils'
import { BackButton, useSystemBack } from './BackButton'
import { ShellContext, type ShellState } from './shellContext'

/** Has the keys for the window work in the pane too: its palette, and F6 to its sidebar. */
function useWindowKeys() {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const inTerminal = event.target instanceof Element && event.target.closest('[data-terminal]') !== null
      const isSidebar = event.key === 'F6' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey && !inTerminal
      if ((!isSidebar && !opensPalette(event, inTerminal)) || document.querySelector('[role="dialog"], [role="alertdialog"]')) return
      event.preventDefault()
      event.stopPropagation()
      if (!event.repeat) askWindow(isSidebar ? 'sidebar' : 'palette')
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [])
}

/** PaneShell is what stands around a page in a pane: next to nothing. The header, the sidebar, the
 *  alerts and the updates are the window's (RootLayout). */
export function PaneShell() {
  const { status: daemonStatus, healthz, lastContactAgo } = useDaemonLiveness()
  const { snapshot: own, loading, error, usingPoll } = useSessionsDerived()
  const { snapshot, servers, selfName, retryServer } = useFleet(own)
  const { toasts, toast, dismiss } = useToast()
  useEffect(() => setPalette(healthz?.palette), [healthz?.palette])
  usePane()
  useWindowKeys()
  useSystemBack()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const routeId = useRouterState({ select: (s) => s.matches.at(-1)?.routeId })
  const isSession = routeId === '/sessions/$sessionId'
  const fillsPage = isSession || routeId === '/editor' || routeId === '/browser'
  const touch = useCoarsePointer()
  const browser = useBrowserRuntime(touch, /^\/(browser|setup|settings)(\/|$)/.test(pathname))

  const shell: ShellState = {
    daemonStatus,
    healthz,
    browser,
    lastContactAgo,
    snapshot,
    servers,
    selfName,
    retryServer,
    loading,
    error,
    usingPoll,
    aroundTerminal: 'page',
    toast,
    openPalette: () => askWindow('palette'),
    openResume: () => askWindow('resume'),
  }
  return (
    <ShellContext.Provider value={shell}>
      <ToastProvider>
        <div className="group/shell flex h-full w-full flex-col atmosphere overflow-hidden text-foreground" data-needs-you={isAsked(snapshot, servers) || undefined}>
          {!fillsPage && <Cove {...moorings(snapshot, servers)} />}
          {!isSession && <PaneBar back={<BackButton />} />}
          {daemonStatus === 'down' && !healthz?.update?.job?.running && (
            <div className="group-has-[[data-terminal],[data-chat],[data-restarting]]/shell:hidden">
              <DaemonDownOverlay lastContactAgo={lastContactAgo} />
            </div>
          )}
          <main id="main-content" tabIndex={-1} className={cn('relative min-h-0 min-w-0 flex-1 overflow-y-auto overflow-x-hidden overscroll-none outline-none', !fillsPage && 'px-4 pb-8 pt-4 lg:px-6')}>
            <div className="mx-auto w-full max-w-7xl has-[>[data-fill-page]]:h-full has-[>[data-fill-page]]:max-w-none">
              <Outlet />
            </div>
          </main>
        </div>
        <Toaster toasts={toasts} onDismiss={dismiss} />
      </ToastProvider>
    </ShellContext.Provider>
  )
}
