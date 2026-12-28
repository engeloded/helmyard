import type { SessionView } from '@/components/chat/sessionView'
import { openInNewWindow } from '@/lib/newWindow'
import { CHOOSING_HASH, sessionHref, sessionOf } from './address'
import type { OpenRequest, WindowAction } from './messages'
import { IN_PANE, panePlace, tell } from './pane'
import { commandOf, type Command, type KeyPlace } from './shortcuts'

// How anything on a page asks for tabs and panes, wherever it stands: in a pane it asks the window, and
// in the window itself whoever has the tabs (useWorkspace).

export interface Desk {
  open: (request: OpenRequest) => void
  command: (command: Command) => void
  action: (action: WindowAction) => void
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

const isIdle = (command: Command) => (IN_PANE ? panePlace().idle.includes(command) : (desk?.isIdle(command) ?? true))

/** Has the shortcuts work in a page, before anything in it takes the keys. A dialog keeps the page
 *  below it as it is, and a key that would change nothing is the page's. */
export function hearKeys(page: Window, place: KeyPlace = 'page'): () => void {
  const onKey = (event: KeyboardEvent) => {
    const command = commandOf(event, place)
    if (!command || isIdle(command) || document.querySelector('[role="dialog"], [role="alertdialog"]')) return
    event.preventDefault()
    event.stopPropagation()
    if (!event.repeat) askCommand(command)
  }
  page.addEventListener('keydown', onKey, true)
  return () => page.removeEventListener('keydown', onKey, true)
}

/** The same for VS Code, which is a frame of its own inside a page. A click there is one in the pane. */
export function hearEditor(frame: HTMLIFrameElement) {
  const editor = frame.contentWindow
  if (!editor) return
  hearKeys(editor, 'editor')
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
