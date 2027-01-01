import { isPage, pathOf } from './address'
import { afterTabNumber, isSplit, type Pane, type Tab, type Workspace } from './state'
import { clampRatio, leavesOf, type Tree } from './tree'

// The layout in the storage of this browser window. What is read may be of another version, or broken.

const DEEPEST = 12
const LONGEST_NAME = 200

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value)
const isId = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value > 0

function readTree(raw: unknown, depth = 0): Tree | null {
  if (isId(raw)) return raw
  if (!isRecord(raw) || depth > DEEPEST || (raw.dir !== 'row' && raw.dir !== 'col') || typeof raw.ratio !== 'number' || !Number.isFinite(raw.ratio)) return null
  const a = readTree(raw.a, depth + 1)
  const b = readTree(raw.b, depth + 1)
  return a === null || b === null ? null : { dir: raw.dir, ratio: clampRatio(raw.ratio), a, b }
}

type StoredTab = Omit<Tab, 'number'> & { number?: number }

function readTab(raw: unknown): StoredTab | null {
  if (!isRecord(raw) || !isId(raw.id)) return null
  const tree = readTree(raw.tree)
  if (tree === null) return null
  const leaves = leavesOf(tree)
  const name = typeof raw.name === 'string' && raw.name.trim() ? { name: raw.name.slice(0, LONGEST_NAME) } : {}
  const number = isId(raw.number) ? raw.number : undefined
  return { id: raw.id, number, ...name, tree, focused: leaves.find((id) => id === raw.focused) ?? leaves[0], enlarged: raw.enlarged === true && leaves.length > 1 }
}

function numberTabs(tabs: StoredTab[]): Tab[] {
  const reserved = new Set(tabs.map((tab) => tab.number))
  const seen = new Set<number>()
  let next = 1
  return tabs.map((tab) => {
    if (tab.number !== undefined && !seen.has(tab.number)) {
      seen.add(tab.number)
      return { ...tab, number: tab.number }
    }
    while (reserved.has(next)) next++
    return { ...tab, number: next++ }
  })
}

/** The stored layout, or null when any part of it does not fit the others. What was closed is not
 *  brought over a reload. */
export function readWorkspace(text: string | null): Workspace | null {
  let raw: unknown
  try {
    raw = JSON.parse(text ?? '')
  } catch {
    return null
  }
  if (!isRecord(raw) || !Array.isArray(raw.tabs) || raw.tabs.length === 0 || !isRecord(raw.panes)) return null
  const tabs = raw.tabs.map(readTab)
  if (tabs.some((tab) => tab === null)) return null
  const known = numberTabs(tabs as StoredTab[])
  const ids = known.flatMap((tab) => leavesOf(tab.tree))
  const all = [...known.map(({ id }) => id), ...ids]
  if (new Set(all).size !== all.length) return null
  const stored = raw.panes
  const panes = ids.map((id): [number, Pane] | null => {
    const pane = stored[id]
    return isRecord(pane) && (pane.href === '' || isPage(pane.href)) ? [id, { href: pane.href }] : null
  })
  if (panes.some((pane) => pane === null)) return null
  const current = known.find(({ id }) => id === raw.current)?.id ?? known[0].id
  const first = ids.find((id) => id === raw.first)
  const highest = Math.max(...known.map((tab) => tab.number))
  const nextTabNumber = isId(raw.nextTabNumber) ? raw.nextTabNumber : afterTabNumber(highest)
  return { nextTabNumber, ...(first !== undefined && { first }), next: Math.max(...all) + 1, current, tabs: known, panes: Object.fromEntries(panes as [number, Pane][]), closed: [] }
}

/** What is stored of it, null where there is nothing to bring back. */
export const writeWorkspace = (ws: Workspace): string | null => {
  const { closed: _, next: __, ...rest } = ws
  const [tab] = ws.tabs
  // Preserve a Browser pane's identity when a split collapses to one page.
  const hasBrowser = pathOf(ws.panes[tab.focused].href) === '/browser'
  return isSplit(ws) || tab.name !== undefined || tab.number !== 1 || ws.nextTabNumber !== 2 || hasBrowser ? JSON.stringify(rest) : null
}
