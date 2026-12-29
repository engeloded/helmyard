import { createElement, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { LeaveDialog } from '@/components/settings/SettingsNotes'
import { giveLayersEntries } from '@/lib/backLayers'
import { viewChoice } from '@/lib/view'
import { windowHref } from '@/lib/workspace/address'
import { hearKeys, pageInView, takeDesk } from '@/lib/workspace/ask'
import { hearClicks } from '@/lib/workspace/clicks'
import { makeDesk, withPage, type Shell, type WorkspaceDesk } from '@/lib/workspace/desk'
import { useHasEdits } from '@/lib/workspace/edits'
import { paneShowing } from '@/lib/workspace/open'
import { focusedPane, isSplit, type Workspace } from '@/lib/workspace/state'
import { getWorkspace, setWorkspace, useWorkspaceState } from '@/lib/workspace/store'
import { useCanSplit } from '@/lib/workspace/useCanSplit'
import { onAlertAsked } from '@/pwa/registerSW'

/** Whether the window shows its pages in frames: from the first split or second tab on, until it is
 *  loaded again. With one pane left it goes on so, since a page that is put elsewhere loads anew. For the
 *  same reason a window that becomes narrow, or wide again, waits for changes that are not saved. */
function useFrames(canSplit: boolean, ws: Workspace): boolean {
  const isHeld = useHasEdits()
  const [isActive, setActive] = useState(canSplit && isSplit(ws))
  const wanted = canSplit && (isActive || isSplit(ws))
  if (wanted === isActive || isHeld) return isActive
  setActive(wanted)
  return wanted
}

/** useWorkspace has the tabs and panes of the window. The first page is rendered directly until
 * another tab or pane is opened. */
export function useWorkspace(shell: Shell): { canSplit: boolean; isActive: boolean; desk: WorkspaceDesk; question: ReactNode } {
  const router = useRouter()
  const canSplit = useCanSplit()
  // The address wins over what was stored: a link that was pasted into the window says what to open.
  useState(() => {
    if (window.location.pathname !== '/login') setWorkspace(withPage(getWorkspace(), pageInView()))
  })
  const ws = useWorkspaceState()
  const isActive = useFrames(canSplit, ws)
  const [asked, setAsked] = useState<{ leave: () => void } | null>(null)
  const ask = (leave: () => void) => setAsked({ leave })
  const latest = useRef({ shell, isActive, ask })
  latest.current = { shell, isActive, ask }

  const [desk] = useState(() => makeDesk(router, () => latest.current))

  useLayoutEffect(() => {
    giveLayersEntries(!isActive)
  }, [isActive])

  // The page in the window by itself is what the pane in use would show.
  const address = useRouterState({ select: (s) => s.location.href })
  useEffect(() => {
    if (!isActive && address !== '/login') setWorkspace(withPage(getWorkspace(), address))
  }, [isActive, address])

  // The other way round, the address is that of the pane in use, for a reload and for a copy of it.
  const shown = windowHref(ws.panes[focusedPane(ws)].href)
  useEffect(() => {
    if (isActive && router.history.location.href !== shown) router.history.replace(shown, undefined, { ignoreBlocker: true })
  }, [isActive, shown, router])

  useEffect(() => {
    if (!isActive) return
    const unblock = router.history.block({
      enableBeforeUnload: false,
      blockerFn: ({ nextLocation: { pathname, href }, action }) => {
        if (pathname === '/login') return false
        if (action !== 'PUSH' && action !== 'REPLACE') return desk.asksToStep(href)
        desk.open({ href, place: 'here' })
        return true
      },
    })
    // A step back to a page from before the first split.
    const unsubscribe = router.history.subscribe(({ location: { href, pathname }, action: { type } }) => {
      if (type === 'PUSH' || type === 'REPLACE' || pathname === '/login') return
      desk.step(href)
    })
    return () => {
      unblock()
      unsubscribe()
    }
  }, [isActive, router, desk])

  useEffect(() => {
    if (!isActive) return
    // The page of the settings is in a pane, and the choice of the view shows once there is one page again.
    window.addEventListener('storage', viewChoice.recall)
    const stop = onAlertAsked((url) => paneShowing(getWorkspace(), url) !== undefined)
    return () => {
      window.removeEventListener('storage', viewChoice.recall)
      stop()
    }
  }, [isActive])

  useEffect(() => {
    if (!canSplit && !isActive) return
    const stops = [takeDesk(desk), hearKeys(window), hearClicks(isActive)]
    return () => stops.forEach((stop) => stop())
  }, [canSplit, isActive, desk])

  const answer = (leave?: () => void) => {
    setAsked(null)
    leave?.()
  }
  return { canSplit, isActive, desk, question: asked && createElement(LeaveDialog, { onStay: () => answer(), onLeave: () => answer(asked.leave) }) }
}
