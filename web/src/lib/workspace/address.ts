import type { SessionView } from '@/components/chat/sessionView'

// A pane shows a page of the app, which is known by its address. Everything the window knows of what is
// in a pane it reads from there.

export interface SessionAddress {
  /** The session, as in the words of its row. */
  ref: string
  view?: SessionView
}

/** A base for addresses without one. It is never asked. */
const BASE = 'http://sessionbay.invalid'

/** The address of the window while the user chooses for a new pane. It is home, since a pane that shows
 *  nothing has no address, and yet another one, or a way from there to home would lead nowhere. */
export const CHOOSING_HASH = '#new-pane'
export const windowHref = (pane: string) => pane || `/${CHOOSING_HASH}`

/** Whether a pane may show it: a page of this app, and not the login, which is the window's own. */
export function isPage(href: unknown): href is string {
  if (typeof href !== 'string' || !href.startsWith('/')) return false
  try {
    const url = new URL(href, BASE)
    return url.origin === BASE && !/^\/(login|api|vscode|assets)(\/|$)/.test(url.pathname)
  } catch {
    return false
  }
}

export function sessionOf(href: string): SessionAddress | null {
  const ref = /^\/sessions\/([^/?#]+)\/?(?:[?#]|$)/.exec(href)?.[1]
  if (!ref) return null
  const view = new URL(href, BASE).searchParams.get('view')
  try {
    return { ref: decodeURIComponent(ref), ...((view === 'chat' || view === 'terminal') && { view }) }
  } catch {
    return null // a broken escape names no session
  }
}

/** A pane can return to the other explicit view, but a missing view might be either one. */
export function sessionIsTaken(target: SessionAddress, pages: readonly string[]): boolean {
  return pages.some((href) => {
    const other = sessionOf(href)
    return other?.ref === target.ref && (!other.view || !target.view || other.view === target.view)
  })
}

export const sessionHref = (ref: string, view?: SessionView) => `/sessions/${encodeURIComponent(ref)}${view ? `?view=${view}` : ''}`

export const pathOf = (href: string) => new URL(href, BASE).pathname

/** The folder that an address of the editor names. */
export const folderOf = (href: string) => (pathOf(href) === '/editor' ? (new URL(href, BASE).searchParams.get('folder') ?? undefined) : undefined)
