import type { Dragged } from './drag'
import type { OpenRequest } from './messages'
import { paneShowing, sideWithRoom, type Room } from './open'
import { graftTab, hasMany, placePane, swapPanes, tabOf, type Workspace } from './state'
import type { PaneBox, Side } from './tree'

// Where something that is dragged may be dropped, and what comes of it.

export type Zone = Side | 'here'
/** Beside a pane or in its place, or a tab of its own. */
export type Target = { pane: number; place: Zone } | 'new tab'

/** The outer part of a pane, on each side, that splits it. */
const EDGE = 0.25
const LABELS: Record<Side, string> = { left: 'Split left', right: 'Split right', up: 'Split up', down: 'Split down' }

/** The pane under a point, and the part of it. The point and the boxes are in percent. */
export function zoneAt(panes: PaneBox[], x: number, y: number): { box: PaneBox; zone: Zone } | null {
  const box = panes.find((pane) => x >= pane.x && x <= pane.x + pane.w && y >= pane.y && y <= pane.y + pane.h)
  if (!box) return null
  const across = (x - box.x) / box.w
  const down = (y - box.y) / box.h
  const edges: [Side, number][] = [['left', across], ['right', 1 - across], ['up', down], ['down', 1 - down]]
  const [side, away] = edges.reduce((nearest, edge) => (edge[1] < nearest[1] ? edge : nearest))
  return { box, zone: away < EDGE ? side : 'here' }
}

/** What a drop on that part of a pane would do, or null where it would do nothing. */
export function planDrop(ws: Workspace, what: Dragged, pane: number, zone: Zone, room: Room): { place: Zone; label: string } | null {
  if (what.kind === 'page' && paneShowing(ws, what.href) === pane) return null
  if (what.kind === 'pane' && (what.id === pane || !ws.panes[what.id])) return null
  if (what.kind === 'tab' && (zone === 'here' || !ws.tabs.some((tab) => tab.id === what.id) || tabOf(ws, pane)?.id === what.id)) return null
  if (zone === 'here') return { place: zone, label: what.kind === 'page' ? 'Open here' : 'Swap' }
  const place = sideWithRoom(zone, room) as Side | null
  return place && { place, label: LABELS[place] }
}

/** What a drop straight on a tab does: it goes right of the pane in use there, or below it. */
export function planOnTab(ws: Workspace, what: Dragged, tab: number, roomOf: (pane: number) => Room): Target | null {
  const pane = ws.tabs.find(({ id }) => id === tab)?.focused
  if (what.kind === 'tab' || pane === undefined) return null
  const plan = planDrop(ws, what, pane, 'right', roomOf(pane))
  return plan && { pane, place: plan.place }
}

/** Whether a drop beside the tabs makes a new one of it. A pane that has its tab alone has one. */
export function mayBeNewTab(ws: Workspace, what: Dragged): boolean {
  if (what.kind === 'page') return true
  const tab = what.kind === 'pane' ? tabOf(ws, what.id) : undefined
  return tab !== undefined && hasMany(tab)
}

export function dropInto(ws: Workspace, what: Dragged, to: Target, open: (request: OpenRequest, from?: number) => void, goTo: (next: Workspace) => void) {
  if (what.kind === 'page') {
    if (to === 'new tab') return open({ href: what.href, place: 'tab' })
    // A session that is open elsewhere comes here, as it does to a side.
    const shown = paneShowing(ws, what.href)
    if (to.place === 'here' && shown !== undefined) return goTo(placePane(ws, shown, 'here', to.pane))
    return open({ href: what.href, place: to.place }, to.pane)
  }
  if (what.kind === 'tab') {
    if (to !== 'new tab' && to.place !== 'here') goTo(graftTab(ws, what.id, to.place, to.pane))
    return
  }
  if (!ws.panes[what.id]) return
  if (to === 'new tab') return goTo(placePane(ws, what.id, 'tab', what.id))
  goTo(to.place === 'here' ? swapPanes(ws, what.id, to.pane) : placePane(ws, what.id, to.place, to.pane))
}
