import { useEffect, useSyncExternalStore } from 'react'
import { pathOf } from './address'
import { IN_PANE, tell } from './pane'
import type { Workspace } from './state'

// Pages with changes that nobody saved. A page asks by itself before a link in it leads away; before it
// is closed or loaded anew by what the user does with tabs and panes, the window has to ask.

/** The page that the window shows by itself, beside the panes by their ids. */
export const PAGE = 0

/** Whose changes there are, and the path under which they are kept: the settings are one page with an
 *  address for each section. */
let edits: ReadonlyMap<number, string> = new Map()
const listeners = new Set<() => void>()

export function setEdits(id: number, within: string | null) {
  if ((edits.get(id) ?? null) === within) return
  const others = [...edits].filter(([other]) => other !== id)
  edits = new Map(within === null ? others : [...others, [id, within]])
  listeners.forEach((listener) => listener())
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}
export const useHasEdits = () => useSyncExternalStore(subscribe, () => edits.size > 0)

/** Whether an address is where the changes are kept: under the path, and with the parameters that are
 *  named there. An empty one is one that the address has not. */
const isWithin = (href: string, within: string) => {
  const [path, named] = within.split('?')
  const has = new URLSearchParams(href.split('#')[0].split('?')[1])
  // A path alone is that of a page with an address for each part.
  return (pathOf(href || '/') === path || (named === undefined && pathOf(href || '/').startsWith(`${path}/`))) && [...new URLSearchParams(named)].every(([name, value]) => (has.get(name) ?? '') === value)
}

/** The page at this address, told apart by these parameters. */
export function withinOf(href: string, names: string[]) {
  const has = new URLSearchParams(href.split('#')[0].split('?')[1])
  return `${pathOf(href)}?${new URLSearchParams(names.map((name) => [name, has.get(name) ?? '']))}`
}

/** The panes whose changes would be lost in another layout. */
export const lostIn = (next: Workspace): number[] =>
  [...edits].flatMap(([id, within]) => (id !== PAGE && !(next.panes[id] && isWithin(next.panes[id].href, within)) ? [id] : []))
export const hasEdits = (id: number) => edits.has(id)

/** What the parts of this page say. The window hears the narrowest: where that is kept, the others are. */
const here = new Map<symbol, string>()
function say(part: symbol, within: string | null) {
  if (within === null) here.delete(part)
  else here.set(part, within)
  const narrowest = [...here.values()].sort((one, other) => other.length - one.length)[0] ?? null
  if (IN_PANE) tell({ kind: 'edits', within: narrowest })
  else setEdits(PAGE, narrowest)
}

/** Has the window know that this page has changes, for as long as it has them. */
export function useUnsaved(isDirty: boolean, within: string) {
  useEffect(() => {
    if (!isDirty) return
    const part = Symbol('changes')
    say(part, within)
    return () => say(part, null)
  }, [isDirty, within])
}
