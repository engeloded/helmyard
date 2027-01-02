import { sessionOf } from './address'
import { addPane, focusPane, placePane, setHref, type Place, type Workspace } from './state'

// Where a page goes that the user opens. A session is in a window once, so that no two panes show the
// same terminal. Only its Chat and its terminal may stand side by side.

/** Whether a pane is large enough to be split in that direction. */
export interface Room {
  beside: boolean
  below: boolean
}

export interface Opened {
  ws: Workspace
  /** The pane that shows it now. */
  pane?: number
  /** What the user may not expect, for a word about it. */
  told?: 'already open' | 'moved' | 'no room'
}

/** The pane that shows a session: in that view if one is asked for, else its terminal first. */
export function paneShowing(ws: Workspace, href: string, inSameView = false): number | undefined {
  const asked = sessionOf(href)
  if (!asked) return undefined
  const found = Object.entries(ws.panes).flatMap(([id, pane]) => {
    const shown = sessionOf(pane.href)
    return shown?.ref === asked.ref ? [{ id: Number(id), view: shown.view }] : []
  })
  const wanted = asked.view ?? 'terminal'
  return (found.find(({ view }) => view === wanted) ?? (inSameView ? undefined : found[0]))?.id
}

/** Below where there is no room beside, and the other way round. Null without room for either. */
export function sideWithRoom(side: Place, room: Room): Place | null {
  if (side === 'here' || side === 'tab') return side
  const isBeside = side === 'left' || side === 'right'
  if (isBeside ? room.beside : room.below) return side
  if (isBeside ? room.below : room.beside) return isBeside ? 'down' : 'right'
  return null
}

/** Opens a page at a place. A plain open of a session goes to where it is open, and any other choice
 *  brings it from there. `alongside` is for the other view of a session, which leaves the first where
 *  it is. */
export function openPage(ws: Workspace, href: string, asked: Place, target: number, room: Room, alongside = false): Opened {
  const open = paneShowing(ws, href, alongside)
  const isChoice = ws.panes[target]?.href === ''
  if (open !== undefined && asked === 'here' && !isChoice) {
    // An alert asks for Chat, where the question can be answered.
    const ends = sessionOf(href)?.view ? setHref(ws, open, href) : ws
    return { ws: focusPane(ends, open), pane: open, told: open === target ? undefined : 'already open' }
  }
  const place = sideWithRoom(asked, room)
  if (place === null) return { ws, told: 'no room' }
  if (open !== undefined) {
    const moved = placePane(ws, open, place, target)
    const stayed = moved === ws || moved.tabs === ws.tabs
    return { ws: moved, pane: open, told: stayed ? 'already open' : 'moved' }
  }
  if (place === 'here') return { ws: focusPane(setHref(ws, target, href), target), pane: target }
  return { ws: addPane(ws, href, place, target), pane: ws.next }
}
