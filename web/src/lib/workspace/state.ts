import { leavesOf, neighbourOf, replaceLeaf, splitLeaf, withoutLeaf, withRatio, type Path, type Side, type Tree } from './tree'

// The tabs of a window and the panes in them. Every function gives a new state and leaves the old one as
// it was. A pane is an address and nothing else, so that nothing of a conversation is ever kept.

export interface Pane {
  /** The page it shows; '' while the user still chooses. */
  href: string
}

export interface Tab {
  id: number
  /** The number assigned when the tab was created, used for its default name. */
  number: number
  /** The custom name, when one was given. */
  name?: string
  tree: Tree
  focused: number
  /** The focused pane has the whole tab, and the others wait behind it. */
  enlarged: boolean
}

/** Something closed, with what it takes to put it back. */
export type Closed =
  | { kind: 'pane'; id: number; pane: Pane; tab: number; before: Tree; after: Tree }
  | { kind: 'tab'; tab: Tab; panes: Record<number, Pane>; index: number }

export interface Workspace {
  /** The id of the next tab or pane. None is used twice. */
  next: number
  nextTabNumber: number
  current: number
  tabs: Tab[]
  panes: Record<number, Pane>
  closed: Closed[]
  /** The pane that has the page which the window showed before there were any. What was in the window's
   *  history then is that page's. */
  first?: number
}

/** Where a pane goes. */
export type Place = 'here' | 'tab' | Side

const MOST_CLOSED = 10

export const afterTabNumber = (number: number): number => number === Number.MAX_SAFE_INTEGER ? 1 : number + 1

export const PICKER: Pane = { href: '' }

export const startWith = (href: string): Workspace => ({
  next: 3, nextTabNumber: 2, current: 1, tabs: [{ id: 1, number: 1, tree: 2, focused: 2, enlarged: false }], panes: { 2: { href } }, closed: [],
})

export const currentTab = (ws: Workspace): Tab => ws.tabs.find((tab) => tab.id === ws.current) ?? ws.tabs[0]
export const focusedPane = (ws: Workspace): number => currentTab(ws).focused
export const tabOf = (ws: Workspace, pane: number): Tab | undefined => ws.tabs.find((tab) => leavesOf(tab.tree).includes(pane))
export const hasMany = (tab: Tab) => typeof tab.tree !== 'number'
/** With one pane in one tab the page has the window for itself. */
export const isSplit = (ws: Workspace) => ws.tabs.length > 1 || hasMany(ws.tabs[0])

const withTab = (ws: Workspace, id: number, change: (tab: Tab) => Tab): Workspace => ({ ...ws, tabs: ws.tabs.map((tab) => (tab.id === id ? change(tab) : tab)) })
const without = <T>(all: Record<number, T>, ids: number[]): Record<number, T> => Object.fromEntries(Object.entries(all).filter(([id]) => !ids.includes(Number(id))))
const remember = (ws: Workspace, closed: Closed): Workspace => ({ ...ws, closed: [...ws.closed, closed].slice(-MOST_CLOSED) })

export function setHref(ws: Workspace, id: number, href: string): Workspace {
  if (!ws.panes[id] || ws.panes[id].href === href) return ws
  return { ...ws, panes: { ...ws.panes, [id]: { href } } }
}

/** Goes to a pane, wherever it is. */
export function focusPane(ws: Workspace, id: number): Workspace {
  const tab = tabOf(ws, id)
  if (!tab || (tab.id === ws.current && tab.focused === id)) return ws
  return { ...withTab(ws, tab.id, (was) => ({ ...was, focused: id })), current: tab.id }
}

export const selectTab = (ws: Workspace, id: number): Workspace => (ws.tabs.some((tab) => tab.id === id) ? { ...ws, current: id } : ws)

export const renameTab = (ws: Workspace, id: number, name: string): Workspace =>
  withTab(ws, id, ({ name: _, ...tab }) => (name.trim() ? { ...tab, name: name.trim() } : tab))

export const toggleEnlarged = (ws: Workspace, id: number): Workspace => {
  const tab = tabOf(ws, id)
  return tab && hasMany(tab) ? withTab(focusPane(ws, id), tab.id, (was) => ({ ...was, enlarged: !was.enlarged })) : ws
}

export const setRatio = (ws: Workspace, tab: number, path: Path, ratio: number): Workspace => withTab(ws, tab, (was) => ({ ...was, tree: withRatio(was.tree, path, ratio) }))

/** Goes to the tab after or before the one in view, and from the last to the first. */
export function stepTab(ws: Workspace, to: 'next' | 'previous'): Workspace {
  const { length } = ws.tabs
  return selectTab(ws, ws.tabs[(ws.tabs.indexOf(currentTab(ws)) + (to === 'next' ? 1 : length - 1)) % length].id)
}

/** Goes to the pane on that side, or to the next or the previous one of the tab. */
export function stepPane(ws: Workspace, to: Side | 'next' | 'previous'): Workspace {
  const { tree, focused } = currentTab(ws)
  const all = leavesOf(tree)
  const turn = to === 'next' ? 1 : all.length - 1
  const id = to === 'next' || to === 'previous' ? all[(all.indexOf(focused) + turn) % all.length] : neighbourOf(tree, focused, to)
  return id === undefined ? ws : focusPane(ws, id)
}

/** Takes a pane out of its tab. A tab without one goes, and the one that takes its place is next. */
function detach(ws: Workspace, id: number): Workspace {
  const tab = tabOf(ws, id)
  if (!tab) return ws
  const tree = withoutLeaf(tab.tree, id)
  if (tree === null) {
    const index = ws.tabs.indexOf(tab)
    const tabs = ws.tabs.filter((other) => other !== tab)
    return { ...ws, tabs, current: ws.current === tab.id ? ((tabs[index] ?? tabs.at(-1))?.id ?? 0) : ws.current }
  }
  return withTab(ws, tab.id, (was) => ({ ...was, tree, enlarged: false, focused: was.focused === id ? leavesOf(tree)[0] : was.focused }))
}

/** Puts a pane somewhere: beside `target`, in its place, or in a tab of its own. It may be in the window
 *  already, and goes from there then. */
export function placePane(ws: Workspace, id: number, place: Place, target: number): Workspace {
  const goal = tabOf(ws, target)
  if (place !== 'tab' && (id === target || !goal)) return focusPane(ws, id)
  const from = tabOf(ws, id)
  if (place === 'tab' && from && !hasMany(from)) return focusPane(ws, id)
  const free = detach(ws, id)
  if (place === 'tab' || !goal) {
    const used = new Set(ws.tabs.map((tab) => tab.number))
    for (const entry of ws.closed) if (entry.kind === 'tab') used.add(entry.tab.number)
    let number = ws.nextTabNumber
    while (used.has(number)) number = afterTabNumber(number)
    const tab: Tab = { id: ws.next, number, tree: id, focused: id, enlarged: false }
    return { ...free, next: ws.next + 1, nextTabNumber: afterTabNumber(number), tabs: [...free.tabs, tab], current: tab.id }
  }
  const placed = withTab(free, goal.id, (tab) => ({
    ...tab, focused: id, enlarged: false, tree: place === 'here' ? replaceLeaf(tab.tree, target, id) : splitLeaf(tab.tree, target, id, place),
  }))
  return { ...placed, current: goal.id, panes: place === 'here' ? without(placed.panes, [target]) : placed.panes }
}

export const addPane = (ws: Workspace, href: string, place: Place, target: number): Workspace =>
  placePane({ ...ws, next: ws.next + 1, panes: { ...ws.panes, [ws.next]: { href } } }, ws.next, place, target)

/** Has two panes change places, also between tabs, and goes to the first. */
export function swapPanes(ws: Workspace, id: number, other: number): Workspace {
  if (id === other || !tabOf(ws, id) || !tabOf(ws, other)) return ws
  const swapped = (pane: number) => (pane === id ? other : pane === other ? id : pane)
  const swap = (tree: Tree): Tree => (typeof tree === 'number' ? swapped(tree) : { ...tree, a: swap(tree.a), b: swap(tree.b) })
  return focusPane({ ...ws, tabs: ws.tabs.map((tab) => ({ ...tab, tree: swap(tab.tree), focused: swapped(tab.focused) })) }, id)
}

/** Puts all the panes of a tab, as they stand, on one side of a pane of another one. */
export function graftTab(ws: Workspace, id: number, side: Side, target: number): Workspace {
  const from = ws.tabs.find((tab) => tab.id === id)
  const goal = tabOf(ws, target)
  if (!from || !goal || goal === from) return ws
  const rest = { ...ws, tabs: ws.tabs.filter((tab) => tab !== from), current: goal.id }
  return withTab(rest, goal.id, (tab) => ({ ...tab, focused: from.focused, enlarged: false, tree: splitLeaf(tab.tree, target, from.tree, side) }))
}

/** Puts a tab before the one that is at `to` now, or at the end. */
export function moveTab(ws: Workspace, id: number, to: number): Workspace {
  const from = ws.tabs.findIndex((tab) => tab.id === id)
  const at = to > from ? to - 1 : to
  if (from < 0 || at === from) return ws
  const rest = ws.tabs.filter((tab) => tab.id !== id)
  return { ...ws, tabs: [...rest.slice(0, at), ws.tabs[from], ...rest.slice(at)] }
}

/** Takes a pane out of the window for good, for one that goes on elsewhere. The last one stays. */
export function removePane(ws: Workspace, id: number): Workspace {
  if (!isSplit(ws) || !ws.panes[id]) return ws
  return { ...detach(ws, id), panes: without(ws.panes, [id]) }
}

/** Closes a pane, and with the last one its tab. The last pane of the window stays. */
export function closePane(ws: Workspace, id: number): Workspace {
  const tab = tabOf(ws, id)
  if (!tab || !isSplit(ws)) return ws
  if (!hasMany(tab)) return closeTab(ws, tab.id)
  const next = removePane(ws, id)
  return remember(next, { kind: 'pane', id, pane: ws.panes[id], tab: tab.id, before: tab.tree, after: tabOf(next, leavesOf(tab.tree).find((leaf) => leaf !== id)!)!.tree })
}

export function closeTab(ws: Workspace, id: number): Workspace {
  const index = ws.tabs.findIndex((tab) => tab.id === id)
  if (index < 0 || ws.tabs.length < 2) return ws
  const tab = ws.tabs[index]
  const inside = leavesOf(tab.tree)
  const tabs = ws.tabs.filter((other) => other !== tab)
  const next = { ...ws, tabs, panes: without(ws.panes, inside), current: ws.current === id ? (tabs[index] ?? tabs[index - 1]).id : ws.current }
  return remember(next, { kind: 'tab', tab, index, panes: Object.fromEntries(inside.map((pane) => [pane, ws.panes[pane]])) })
}

const isSame = (a: Tree, b: Tree): boolean =>
  typeof a === 'number' || typeof b === 'number' ? a === b : a.dir === b.dir && isSame(a.a, b.a) && isSame(a.b, b.b)

/** Puts back what was closed last: into its old place, if the tab is still as it was then. `isShown`
 *  tells of a page that the window shows by now, which does not come a second time. */
export function reopen(ws: Workspace, isShown: (href: string) => boolean = () => false): Workspace {
  const last = ws.closed.at(-1)
  if (!last) return ws
  const rest = { ...ws, closed: ws.closed.slice(0, -1) }
  if (last.kind === 'pane') {
    if (isShown(last.pane.href)) return rest
    const back = { ...rest, panes: { ...rest.panes, [last.id]: last.pane } }
    const tab = ws.tabs.find(({ id }) => id === last.tab)
    if (!tab || !isSame(tab.tree, last.after)) return placePane(back, last.id, 'right', focusedPane(ws))
    return { ...withTab(back, tab.id, (was) => ({ ...was, tree: last.before, focused: last.id, enlarged: false })), current: tab.id }
  }
  const gone = leavesOf(last.tab.tree).filter((id) => isShown(last.panes[id].href))
  const tree = gone.reduce<Tree | null>((left, id) => left && withoutLeaf(left, id), last.tab.tree)
  if (tree === null) return rest
  const focused = gone.includes(last.tab.focused) ? leavesOf(tree)[0] : last.tab.focused
  const tab: Tab = { ...last.tab, tree, focused, enlarged: last.tab.enlarged && typeof tree !== 'number' }
  return { ...rest, panes: { ...rest.panes, ...without(last.panes, gone) }, tabs: [...rest.tabs.slice(0, last.index), tab, ...rest.tabs.slice(last.index)], current: tab.id }
}
