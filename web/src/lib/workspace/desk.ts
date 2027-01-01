import type { useRouter } from '@tanstack/react-router'
import { AUTH_INVALID_EVENT } from '@/api/client'
import { giveLayersEntries, leaveLayers } from '@/lib/backLayers'
import { openInNewWindow } from '@/lib/newWindow'
import type { ToastFn } from '@/routes/shellContext'
import { pathOf, sessionOf, windowHref } from './address'
import { releaseBrowserPane } from './browserPane'
import { pageInView, type Desk } from './ask'
import { hasEdits, lostIn, PAGE, setEdits } from './edits'
import { attend, sendTo, setTyping } from './frames'
import { draggedFrom, setDragged, type Dragged } from './drag'
import { dropInto, type Target } from './drop'
import { idleCommands } from './idle'
import type { FromPane, OpenRequest, WindowAction } from './messages'
import { openPage, paneShowing, type Opened } from './open'
import { ANYWHERE, roomFor } from './room'
import type { Command } from './shortcuts'
import { closePane, closeTab, focusedPane, focusPane, isSplit, placePane, removePane, reopen, selectTab, setHref, stepPane, stepTab, tabOf, toggleEnlarged, type Workspace } from './state'
import { getWorkspace, setWorkspace } from './store'
import type { Side } from './tree'

const TOAST = 'workspace'

/** What a window does for its panes, beside those that `Desk` has for any page. */
export interface WorkspaceDesk extends Desk {
  /** For the pane in use, or for another one. */
  command: (command: Command, pane?: number) => void
  /** Something that a pane says. */
  hear: (pane: number, message: FromPane) => void
  closeTab: (tab: number) => void
  /** Goes where a step in the history of the window led. */
  step: (href: string) => void
  /** Whether such a step has to wait for an answer of the user. */
  asksToStep: (href: string) => boolean
  selectTab: (tab: number) => void
  drop: (what: Dragged, to: Target) => void
}

/** Whether an address leads to what a pane shows. A session without a view fits either.
 *  The bare pull request path explicitly shows the list. */
function isAt(pane: string, href: string): boolean {
  if (href === windowHref('')) return pane === ''
  if (href === '/pulls' || href === '/pulls/') return pane === href
  const [shown, asked] = [sessionOf(pane), sessionOf(href)]
  return (pane || '/') === href || pathOf(pane || '/') === href || (shown !== null && shown.ref === asked?.ref && !asked.view)
}

/** The layout with the page of the window's address in a pane, by itself the one in use. */
export const withPage = (ws: Workspace, href: string, pane = focusedPane(ws)): Workspace =>
  isAt(ws.panes[pane].href, href) ? focusPane(ws, pane) : openPage(ws, href === windowHref('') ? '/' : href, 'here', pane, ANYWHERE).ws

/** The way back from the first page of the window leads to those that it showed before it had panes, and
 *  they are of the pane that got its page. The others never showed them. */
const steppedTo = (ws: Workspace, href: string): Workspace =>
  href === windowHref('') ? ws : withPage(ws, href, ws.first !== undefined && ws.panes[ws.first] ? ws.first : focusedPane(ws))

export interface Shell {
  toast: ToastFn
  openPalette: () => void
  openResume: () => void
}

/** Tells the panes that are to show another page. */
function sendChanges(before: Workspace, next: Workspace, replace = false) {
  for (const [id, { href }] of Object.entries(next.panes)) {
    const was = before.panes[Number(id)]
    if (was?.href && href && was.href !== href) sendTo(Number(id), { kind: 'go', href, replace })
  }
}

type Router = ReturnType<typeof useRouter>

interface Now {
  shell: Shell
  isActive: boolean
  /** Asks whether changes that are not saved may be lost. */
  ask: (leave: () => void) => void
}

export function makeDesk(router: Router, now: () => Now): WorkspaceDesk {
  const say: ToastFn = (message) => now().shell.toast({ key: TOAST, ...message })

  /** What the user does now, from its start: it is done again once the question before it is answered, on
   *  the layout as it is by then. */
  let again = () => {}
  const act =
    <A extends unknown[]>(run: (...args: A) => void) =>
    (...args: A) => {
      again = () => act(run)(...args)
      run(...args)
    }

  /** Whether nothing is lost by it, or the user said that it may be. Else the user is asked. */
  const mayLose = (ids: number[]): boolean => {
    const lost = ids.filter(hasEdits)
    if (lost.length === 0) return true
    const goOn = again
    now().ask(() => {
      lost.forEach((id) => setEdits(id, null))
      goOn()
    })
    return false
  }

  /** Takes the new layout. With the first split or second tab the page moves into a frame. */
  const change = (next: Workspace, then?: () => void, replace = false) => {
    const before = getWorkspace()
    const isFirst = !now().isActive && isSplit(next)
    if (!mayLose(isFirst ? [PAGE] : now().isActive ? lostIn(next) : [])) return
    const done = () => {
      for (const id of Object.keys(before.panes).map(Number)) {
        if (!next.panes[id]) releaseBrowserPane(id)
      }
      setWorkspace(next)
      then?.()
    }
    if (!isFirst) {
      done()
      if (now().isActive) sendChanges(before, next, replace)
      return
    }
    leaveLayers(() => {
      giveLayersEntries(false)
      setWorkspace({ ...next, first: focusedPane(before) })
      then?.()
    })
  }

  /** The layout as it is, with the page in view where there is one page only. */
  const layout = () => {
    const ws = getWorkspace()
    return now().isActive ? ws : setHref(ws, focusedPane(ws), pageInView())
  }

  const goTo = (next: Workspace, pane = focusedPane(next), flash = false, then?: () => void) =>
    change(next, () => {
      if (now().isActive || isSplit(next)) attend(pane, flash)
      then?.()
    })

  const finish = ({ ws, pane, told }: Opened) => {
    if (told === 'no room') return say({ title: 'There is no room for another pane here.', action: { label: 'New tab', onClick: () => command('new tab') } })
    goTo(ws, pane, told !== undefined, () => {
      if (told === 'moved') say({ title: 'It was open already, so it moved here.' })
      else if (told && !now().isActive && !isSplit(ws)) say({ title: 'It is open here already.' })
    })
  }

  /** Takes a page out of this window, which is open in another one now. */
  const leave = (pane: number) => {
    const ws = layout()
    if (isSplit(ws)) goTo(removePane(ws, pane))
    else if (now().isActive) goTo(setHref(ws, pane, '/'))
    else router.history.push('/', undefined, { ignoreBlocker: true })
  }

  const open = act(({ href, place, alongside, opened }: OpenRequest, from?: number) => {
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
  })

  /** The panes of an ended session go, and nothing brings them back. The last of the window shows Overview. */
  const closeEnded = act((href: string) => {
    const ws = getWorkspace()
    const ref = sessionOf(href)?.ref
    const shown = Object.keys(ws.panes).map(Number).filter((id) => ref && sessionOf(ws.panes[id].href)?.ref === ref)
    if (shown.length === 0) return
    const rest = shown.reduce(removePane, ws)
    const next = shown.filter((id) => rest.panes[id]).reduce((left, id) => setHref(left, id, '/'), rest)
    // The keyboard stays where it is, unless its pane went.
    change(next, () => next.panes[focusedPane(ws)] || attend(focusedPane(next)), true)
  })

  const undo = { label: 'Undo', onClick: () => command('reopen') }

  const shut = act((tab: number) => {
    const ws = getWorkspace()
    if (ws.tabs.length < 2) return say({ title: 'This is the last tab.' })
    goTo(closeTab(ws, tab), undefined, false, () => say({ title: 'Tab closed. Its sessions keep running.', action: undo }))
  })

  const close = (ws: Workspace, pane: number) => {
    if (!isSplit(ws)) return say({ title: 'This is the last tab.' })
    if (tabOf(ws, pane)?.tree === pane) return shut(tabOf(ws, pane)!.id)
    const title = sessionOf(ws.panes[pane].href) ? 'Pane closed. The session keeps running.' : 'Pane closed.'
    goTo(closePane(ws, pane), undefined, false, () => say({ title, action: undo }))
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

  const command: WorkspaceDesk['command'] = act((asked: Command, from?: number) => {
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
      case 'next tab':
        return select(stepTab(ws, 'next').current)
      case 'previous tab':
        return select(stepTab(ws, 'previous').current)
      case 'to a new tab':
        return goTo(placePane(ws, pane, 'tab', pane))
      case 'to a new window':
        if (!mayLose([now().isActive ? pane : PAGE])) return
        openInNewWindow(ws.panes[pane].href || '/')
        return leave(pane)
      default:
        return step(ws, asked as Side | 'next' | 'previous')
    }
  })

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

  /** A step back or forward in the window. */
  const stepTo = act((href: string) => {
    const before = getWorkspace()
    const next = steppedTo(before, href)
    if (!mayLose(lostIn(next))) return
    setWorkspace(next)
    sendChanges(before, next, true)
  })

  return {
    open,
    command,
    action,
    ended: (href) => {
      if (now().isActive) closeEnded(href)
      return now().isActive
    },
    isIdle: (asked) => idleCommands(getWorkspace(), focusedPane(getWorkspace())).includes(asked),
    step: stepTo,
    asksToStep: (href) => {
      if (lostIn(steppedTo(getWorkspace(), href)).length === 0) return false
      stepTo(href)
      return true
    },
    closeTab: shut,
    selectTab: select,
    drop: act((what: Dragged, to: Target) => dropInto(layout(), what, to, open, goTo)),
    hear: (pane, message) => {
      if (!getWorkspace().panes[pane]) return
      if (message.kind === 'at') arrive(pane, message.href, message.stepped)
      if (message.kind === 'focus') comeTo(pane)
      if (message.kind === 'edits') setEdits(pane, message.within)
      if (message.kind === 'typing') setTyping(pane, message.typing)
      if (message.kind === 'command') command(message.command, pane)
      if (message.kind === 'action') action(message.action)
      if (message.kind === 'ended') closeEnded(message.href)
      if (message.kind === 'open') open(message, pane)
      if (message.kind === 'drag') setDragged(draggedFrom(pane, message.what))
    },
  }
}

