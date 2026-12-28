import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { AUTH_INVALID_EVENT } from '@/api/client'
import { giveLayersEntries, leaveLayers } from '@/lib/backLayers'
import { openInNewWindow } from '@/lib/newWindow'
import { passFocus } from '@/lib/passFocus'
import { viewChoice } from '@/lib/view'
import { pathOf, sessionOf } from '@/lib/workspace/address'
import { hearKeys, pageInView, takeDesk, type Desk } from '@/lib/workspace/ask'
import { hearClicks } from '@/lib/workspace/clicks'
import { attend, sendTo } from '@/lib/workspace/frames'
import type { FromPane, OpenRequest, WindowAction } from '@/lib/workspace/messages'
import { openPage, paneShowing, type Opened, type Room } from '@/lib/workspace/open'
import type { Command } from '@/lib/workspace/shortcuts'
import { closePane, closeTab, focusedPane, focusPane, isSplit, placePane, removePane, reopen, selectTab, setHref, stepPane, tabOf, toggleEnlarged, type Workspace } from '@/lib/workspace/state'
import { getWorkspace, setWorkspace, useWorkspaceState } from '@/lib/workspace/store'
import { layOut, type Side } from '@/lib/workspace/tree'
import { useCanSplit } from '@/lib/workspace/useCanSplit'
import { onAlertAsked } from '@/pwa/registerSW'
import type { ToastFn } from '@/routes/shellContext'

/** A pane has to be this large to be split, so that both halves are still of use. */
const LEAST_WIDTH_PX = 560
const LEAST_HEIGHT_PX = 360

const TOAST = 'workspace'
const ANYWHERE: Room = { beside: true, below: true }

/** What a window does for its panes, beside those that `Desk` has for any page. */
export interface WorkspaceDesk extends Desk {
  /** For the pane in use, or for another one. */
  command: (command: Command, pane?: number) => void
  /** Something that a pane says. */
  hear: (pane: number, message: FromPane) => void
  closeTab: (tab: number) => void
  selectTab: (tab: number) => void
}

/** How a pane may be split where it is. */
function roomFor(ws: Workspace, pane: number): Room {
  const stage = document.querySelector('[data-stage]') ?? document.getElementById('main-content')
  const tab = tabOf(ws, pane)
  const box = tab && layOut(tab.tree).panes.find(({ id }) => id === pane)
  if (!stage || !box) return ANYWHERE
  return { beside: (stage.clientWidth * box.w) / 100 >= LEAST_WIDTH_PX, below: (stage.clientHeight * box.h) / 100 >= LEAST_HEIGHT_PX }
}

/** Whether an address leads to what a pane shows. The login brings back the path alone, and an address
 *  without a view fits either. */
function isAt(pane: string, href: string): boolean {
  const [shown, asked] = [sessionOf(pane), sessionOf(href)]
  return (pane || '/') === href || pathOf(pane || '/') === href || (shown !== null && shown.ref === asked?.ref && !asked.view)
}

/** The layout with the page of the window's address in the pane in use. */
const withPage = (ws: Workspace, href: string): Workspace =>
  isAt(ws.panes[focusedPane(ws)].href, href) ? ws : openPage(ws, href, 'here', focusedPane(ws), ANYWHERE).ws

interface Shell {
  toast: ToastFn
  openPalette: () => void
  openResume: () => void
}

/** useWorkspace has the tabs and panes of the window. While there is one page only, the window shows it
 *  by itself and nothing here is in its way. */
export function useWorkspace(shell: Shell): { isActive: boolean; desk: WorkspaceDesk } {
  const router = useRouter()
  const canSplit = useCanSplit()
  // The address wins over what was stored: a link that was pasted into the window says what to open.
  useState(() => {
    if (window.location.pathname !== '/login') setWorkspace(withPage(getWorkspace(), pageInView()))
  })
  const ws = useWorkspaceState()
  const isActive = canSplit && isSplit(ws)
  const latest = useRef({ shell, isActive })
  latest.current = { shell, isActive }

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
  const shown = ws.panes[focusedPane(ws)].href || '/'
  useEffect(() => {
    if (isActive && router.history.location.href !== shown) router.history.replace(shown, undefined, { ignoreBlocker: true })
  }, [isActive, shown, router])

  useEffect(() => {
    if (!isActive) return
    const unblock = router.history.block({
      enableBeforeUnload: false,
      blockerFn: ({ nextLocation: { pathname, href }, action }) => {
        if ((action !== 'PUSH' && action !== 'REPLACE') || pathname === '/login') return false
        desk.open({ href, place: 'here' })
        return true
      },
    })
    // A step back to a page from before the first split.
    const unsubscribe = router.history.subscribe(({ location: { href, pathname }, action: { type } }) => {
      if (type === 'PUSH' || type === 'REPLACE' || pathname === '/login') return
      const before = getWorkspace()
      const next = withPage(before, href)
      setWorkspace(next)
      sendChanges(before, next, true)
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
    if (!canSplit) return
    const stops = [takeDesk(desk), hearKeys(window), hearClicks(isActive)]
    return () => stops.forEach((stop) => stop())
  }, [canSplit, isActive, desk])

  return { isActive, desk }
}

/** Tells the panes that are to show another page. */
function sendChanges(before: Workspace, next: Workspace, replace = false) {
  for (const [id, { href }] of Object.entries(next.panes)) {
    const was = before.panes[Number(id)]
    if (was?.href && href && was.href !== href) sendTo(Number(id), { kind: 'go', href, replace })
  }
}

type Router = ReturnType<typeof useRouter>

function makeDesk(router: Router, now: () => { shell: Shell; isActive: boolean }): WorkspaceDesk {
  const say: ToastFn = (message) => now().shell.toast({ key: TOAST, ...message })

  /** Takes the new layout. Between one page and several the page moves into a frame or out of it. */
  const change = (next: Workspace, then?: () => void) => {
    const before = getWorkspace()
    const done = () => {
      setWorkspace(next)
      then?.()
    }
    if (now().isActive === isSplit(next)) {
      done()
      if (now().isActive) sendChanges(before, next)
    } else if (isSplit(next)) {
      leaveLayers(() => {
        giveLayersEntries(false)
        done()
      })
    } else {
      // The page is there before the frames go, so that no other one shows in between.
      router.history.replace(next.panes[focusedPane(next)].href || '/', undefined, { ignoreBlocker: true })
      void router.load().finally(() => {
        done()
        passFocus('#main-content')
      })
    }
  }

  /** The layout as it is, with the page in view where there is one page only. */
  const layout = () => {
    const ws = getWorkspace()
    return now().isActive ? ws : setHref(ws, focusedPane(ws), pageInView())
  }

  const goTo = (next: Workspace, pane = focusedPane(next), flash = false) => change(next, () => isSplit(next) && attend(pane, flash))

  const finish = ({ ws, pane, told }: Opened) => {
    if (told === 'no room') return say({ title: 'There is no room for another pane here.', action: { label: 'New tab', onClick: () => command('new tab') } })
    if (told === 'moved') say({ title: 'It was open already, so it moved here.' })
    if (!isSplit(ws) && told) say({ title: 'It is open here already.' })
    goTo(ws, pane, told !== undefined)
  }

  /** Takes a page out of this window, which is open in another one now. */
  const leave = (pane: number) => {
    const ws = layout()
    if (isSplit(ws)) goTo(removePane(ws, pane))
    else router.history.push('/')
  }

  const open = ({ href, place, alongside, opened }: OpenRequest, from?: number) => {
    const ws = layout()
    if (place === 'window') {
      if (!opened) openInNewWindow(href)
      const pane = now().isActive ? paneShowing(ws, href, sessionOf(href)?.view !== undefined) : undefined
      if (pane !== undefined) leave(pane)
      return
    }
    if (place === 'here' && !now().isActive) return router.history.push(href)
    const target = from ?? focusedPane(ws)
    finish(openPage(ws, href, place, target, roomFor(ws, target), alongside))
  }

  const undo = { label: 'Undo', onClick: () => command('reopen') }

  const shut = (tab: number) => {
    const ws = getWorkspace()
    if (ws.tabs.length < 2) return say({ title: 'This is the last tab.' })
    goTo(closeTab(ws, tab))
    say({ title: 'Tab closed. Its sessions keep running.', action: undo })
  }

  const close = (ws: Workspace, pane: number) => {
    if (!isSplit(ws)) return say({ title: 'This is the last tab.' })
    if (tabOf(ws, pane)?.tree === pane) return shut(tabOf(ws, pane)!.id)
    goTo(closePane(ws, pane))
    say({ title: sessionOf(ws.panes[pane].href) ? 'Pane closed. The session keeps running.' : 'Pane closed.', action: undo })
  }

  const bringBack = () => {
    const ws = layout()
    if (ws.closed.length === 0) return say({ title: 'Nothing to reopen.' })
    goTo(reopen(ws, (href) => paneShowing(ws, href, true) !== undefined))
  }

  const step = (ws: Workspace, to: Side | 'next' | 'previous') => {
    const next = stepPane(ws, to)
    if (next !== ws) goTo(next)
  }

  const command = (asked: Command, from?: number): void => {
    const ws = layout()
    const pane = from ?? focusedPane(ws)
    const tab = /^tab (\d)$/.exec(asked)?.[1]
    if (tab) {
      const found = ws.tabs[Number(tab) - 1]
      if (found) select(found.id)
      return
    }
    switch (asked) {
      case 'split right':
        return open({ href: '', place: 'right' }, pane)
      case 'split down':
        return open({ href: '', place: 'down' }, pane)
      case 'new tab':
        return open({ href: '/', place: 'tab' })
      case 'reopen':
        return bringBack()
      case 'close':
        return close(ws, pane)
      case 'enlarge':
        return goTo(toggleEnlarged(ws, pane), pane)
      case 'to a new tab':
        return goTo(placePane(ws, pane, 'tab', pane))
      case 'to a new window':
        openInNewWindow(ws.panes[pane].href || '/')
        return leave(pane)
      default:
        return step(ws, asked as Side | 'next' | 'previous')
    }
  }

  const select = (tab: number) => {
    if (isSplit(getWorkspace())) goTo(selectTab(getWorkspace(), tab))
  }

  const action = (asked: WindowAction) => {
    if (asked === 'palette') now().shell.openPalette()
    if (asked === 'resume') now().shell.openResume()
    // As when the window itself finds that it is logged out.
    if (asked === 'login') window.dispatchEvent(new Event(AUTH_INVALID_EVENT))
    if (asked === 'sidebar') document.querySelector<HTMLElement>('[data-sidebar] [data-session-list] [data-item][tabindex="0"], [data-sidebar] button')?.focus()
  }

  /** The keyboard is in a pane now. One that has just loaded can take it late, when the user has left its
   *  tab already, and gives it back then. */
  const comeTo = (pane: number) => {
    const ws = getWorkspace()
    if (tabOf(ws, pane)?.id === ws.current) setWorkspace(focusPane(ws, pane))
    else attend(focusedPane(ws))
  }

  /** A pane shows another page. Two that came to show the same at once would fight for its terminal, so
   *  the one that came second gives way. */
  const arrive = (pane: number, href: string, stepped: boolean) => {
    const ws = getWorkspace()
    const twin = sessionOf(href)?.view && paneShowing(setHref(ws, pane, ''), href, true)
    if (twin) {
      sendTo(pane, { kind: 'go', href: '/', replace: true })
      return goTo(focusPane(setHref(ws, pane, '/'), twin), twin, true)
    }
    const next = setHref(ws, pane, href)
    setWorkspace(stepped ? focusPane(next, pane) : next)
  }

  return {
    open,
    command,
    action,
    closeTab: shut,
    selectTab: select,
    hear: (pane, message) => {
      if (!getWorkspace().panes[pane]) return
      if (message.kind === 'at') arrive(pane, message.href, message.stepped)
      if (message.kind === 'focus') comeTo(pane)
      if (message.kind === 'command') command(message.command, pane)
      if (message.kind === 'action') action(message.action)
      if (message.kind === 'open') open(message, pane)
    },
  }
}

