import type { SessionView } from '@/components/chat/sessionView'
import { hearInEditor, hearShortcuts } from '@/lib/keys/hear'
import { SHORTCUTS, type KeyCommand } from '@/lib/keys/registry'
import { openInNewWindow } from '@/lib/newWindow'
import { CHOOSING_HASH, sessionHref, sessionOf } from './address'
import type { OpenRequest, WindowAction } from './messages'
import { IN_PANE, panePlace, tell } from './pane'
import { COMMANDS, type Command } from './shortcuts'

// How anything on a page asks for tabs and panes, wherever it stands: in a pane it asks the window, and
// in the window itself whoever has the tabs (useWorkspace).

export interface Desk {
  open: (request: OpenRequest) => void
  command: (command: Command) => void
  action: (action: WindowAction) => void
  /** Closes the panes of a session that the user ended. False where there are no panes. */
  ended: (href: string) => boolean
  /** Whether it would change nothing now. */
  isIdle: (command: Command) => boolean
}

let desk: Desk | null = null

export function takeDesk(taken: Desk): () => void {
  desk = taken
  return () => {
    if (desk === taken) desk = null
  }
}

export function openPageAt(request: OpenRequest) {
  if (IN_PANE) tell({ kind: 'open', ...request })
  else if (desk) desk.open(request)
  else if (request.place === 'window' && !request.opened) openInNewWindow(request.href)
}
export const askCommand = (command: Command) => (IN_PANE ? tell({ kind: 'command', command }) : desk?.command(command))
export const askWindow = (action: WindowAction) => (IN_PANE ? tell({ kind: 'action', action }) : desk?.action(action))

/** Closes the panes that show a session which the user has ended. False where the page has to leave by itself. */
export function closeEnded(ref: string): boolean {
  const href = `/sessions/${encodeURIComponent(ref)}`
  if (!IN_PANE) return desk?.ended(href) ?? false
  tell({ kind: 'ended', href })
  return true
}

const isIdle = (command: Command) => (IN_PANE ? panePlace().idle.includes(command) : (desk?.isIdle(command) ?? true))

/** Has the shortcuts of tabs and panes work in a page. A window is opened by the page that got the key, never
 *  after a message to another one: a browser lets only the page do it in which the user just acted. */
export const hearKeys = (): (() => void) =>
  hearShortcuts([
    ...SHORTCUTS.flatMap(({ id }) => (isCommand(id) ? [{ command: id, act: () => askCommand(id), isIdle: () => isIdle(id) }] : [])),
    { command: 'new window', act: () => openInNewWindow('/') },
  ])

const isCommand = (id: KeyCommand): id is KeyCommand & Command => (COMMANDS as readonly string[]).includes(id)

/** The same for VS Code, which is a frame of its own inside a page. A click there is one in the pane. */
export function hearEditor(frame: HTMLIFrameElement) {
  const editor = frame.contentWindow
  if (!editor) return
  hearInEditor(editor)
  for (const event of ['focus', 'pointerdown']) editor.addEventListener(event, () => tell({ kind: 'focus' }), true)
}

let shown: { ref: string; view: SessionView } | null = null

/** The page of a session says how it shows it, which its address does not always tell. */
export function showsView(ref: string, view: SessionView): () => void {
  const mine = { ref, view }
  shown = mine
  return () => {
    if (shown === mine) shown = null
  }
}

/** The page in view, as a pane has to open it to show the same. */
export function pageInView(): string {
  const { pathname, search, hash } = window.location
  const ref = sessionOf(pathname)?.ref
  return ref && shown?.ref === ref ? sessionHref(ref, shown.view) : pathname + search + (hash === CHOOSING_HASH ? '' : hash)
}
