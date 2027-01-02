import { isPage } from './address'
import { COMMANDS, type Command } from './shortcuts'
import type { Side } from './tree'

// All that a window and its panes say to each other. Both are pages of this app at the same address,
// and each looks at who sent a message, and at every part of it, before it does anything.

/** Where the user wants a page. */
export type OpenPlace = 'here' | 'tab' | 'window' | Side
const PLACES: readonly OpenPlace[] = ['here', 'tab', 'window', 'left', 'right', 'up', 'down']

/** What only the window can do for a pane. */
export const WINDOW_ACTIONS = ['palette', 'resume', 'sidebar', 'login'] as const
export type WindowAction = (typeof WINDOW_ACTIONS)[number]

export interface OpenRequest {
  href: string
  place: OpenPlace
  /** It is the other view of a session, which stays where it is. */
  alongside?: boolean
  /** The browser opens the window by itself. */
  opened?: boolean
}

/** What is dragged out of a pane: a link to a page, the pane itself, or nothing any more. */
export type DraggedInPane = { href: string } | 'pane' | null

export type FromPane =
  /** The page of the pane has loaded, and listens. */
  | { kind: 'ready'; href: string }
  /** It shows another page; `stepped` when Back or Forward led there. */
  | { kind: 'at'; href: string; stepped: boolean }
  | { kind: 'title'; title: string }
  | { kind: 'focus' }
  /** It has changes that nobody saved, on the pages under that path; null when it has none any more. */
  | { kind: 'edits'; within: string | null }
  /** Somebody types into its terminal or its chat, which an on-screen keyboard may not cover. */
  | { kind: 'typing'; typing: boolean }
  | { kind: 'command'; command: Command }
  /** The user ended the session of that page. */
  | { kind: 'ended'; href: string }
  | { kind: 'drag'; what: DraggedInPane }
  | { kind: 'action'; action: WindowAction }
  | ({ kind: 'open' } & OpenRequest)

/** What a pane has to know of the window around it. */
export interface PanePlace {
  /** Other panes stand beside it in its tab. */
  many: boolean
  enlarged: boolean
  focused: boolean
  /** It is on the screen: in the tab in view, and not behind an enlarged one. */
  shown: boolean
  /** What would change nothing here, for its keys to be left to the page. */
  idle: Command[]
  /** The sessions that the other panes show, as addresses. */
  others: string[]
}

export type ToPane = ({ kind: 'place' } & PanePlace) | { kind: 'go'; href: string; replace: boolean } | { kind: 'focus' }

const SENDER = 'sessionbay'
const LONGEST_TITLE = 300

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null
const isOneOf = <T extends string>(all: readonly T[], value: unknown): value is T => all.includes(value as T)
const open = (raw: unknown): Record<string, unknown> | null => (isRecord(raw) && raw.from === SENDER ? raw : null)

function readDrag(what: unknown): FromPane | null {
  if (what === null || what === 'pane') return { kind: 'drag', what }
  return isRecord(what) && isPage(what.href) ? { kind: 'drag', what: { href: what.href } } : null
}

export function readFromPane(raw: unknown): FromPane | null {
  const message = open(raw)
  switch (message?.kind) {
    case 'ready':
      return isPage(message.href) ? { kind: 'ready', href: message.href } : null
    case 'ended':
      return isPage(message.href) ? { kind: 'ended', href: message.href } : null
    case 'at':
      return isPage(message.href) ? { kind: 'at', href: message.href, stepped: message.stepped === true } : null
    case 'title':
      return typeof message.title === 'string' ? { kind: 'title', title: message.title.slice(0, LONGEST_TITLE) } : null
    case 'focus':
      return { kind: 'focus' }
    case 'edits':
      return message.within === null || isPage(message.within) ? { kind: 'edits', within: message.within } : null
    case 'typing':
      return { kind: 'typing', typing: message.typing === true }
    case 'drag':
      return readDrag(message.what)
    case 'command':
      return isOneOf(COMMANDS, message.command) ? { kind: 'command', command: message.command } : null
    case 'action':
      return isOneOf(WINDOW_ACTIONS, message.action) ? { kind: 'action', action: message.action } : null
    case 'open':
      // An empty address asks what goes there.
      return (message.href === '' || isPage(message.href)) && isOneOf(PLACES, message.place)
        ? { kind: 'open', href: message.href, place: message.place, ...(message.alongside === true && { alongside: true }), ...(message.opened === true && { opened: true }) }
        : null
    default:
      return null
  }
}

export function readToPane(raw: unknown): ToPane | null {
  const message = open(raw)
  switch (message?.kind) {
    case 'place':
      return Array.isArray(message.others) && Array.isArray(message.idle)
        ? {
            kind: 'place', many: message.many === true, enlarged: message.enlarged === true, focused: message.focused === true, shown: message.shown === true,
            idle: message.idle.filter((command) => isOneOf(COMMANDS, command)), others: message.others.filter(isPage),
          }
        : null
    case 'go':
      return isPage(message.href) ? { kind: 'go', href: message.href, replace: message.replace === true } : null
    case 'focus':
      return { kind: 'focus' }
    default:
      return null
  }
}

/** Sends to a page of this app and to nobody else. */
export const post = (to: Window, message: FromPane | ToPane) => to.postMessage({ from: SENDER, ...message }, window.location.origin)

/** Calls back with what `source` says. Whoever else sends something is not heard. */
export function hear<T>(source: () => Window | null | undefined, read: (raw: unknown) => T | null, heard: (message: T) => void): () => void {
  const onMessage = (event: MessageEvent<unknown>) => {
    if (event.origin !== window.location.origin || !event.source || event.source !== source()) return
    const message = read(event.data)
    if (message) heard(message)
  }
  window.addEventListener('message', onMessage)
  return () => window.removeEventListener('message', onMessage)
}
