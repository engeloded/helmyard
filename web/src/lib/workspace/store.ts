import { useSyncExternalStore } from 'react'
import { forgetClosedBrowserAddresses } from './browser'
import { readWorkspace, writeWorkspace } from './read'
import { isSplit, startWith, type Workspace } from './state'

// The tabs and panes of this window. The storage is that of the window alone, so that two windows have
// their own, and a reload brings them back.

const KEY = 'helmyard-workspace'

const stored = (): Workspace | null => {
  try {
    return readWorkspace(window.sessionStorage.getItem(KEY))
  } catch {
    return null // a browser can refuse its storage
  }
}

function store(ws: Workspace) {
  try {
    const text = writeWorkspace(ws)
    if (text === null) window.sessionStorage.removeItem(KEY)
    else window.sessionStorage.setItem(KEY, text)
  } catch {
    // It holds until the page is loaded again then.
  }
}

let now: Workspace | undefined
const listeners = new Set<() => void>()

export const getWorkspace = (): Workspace => (now ??= stored() ?? startWith('/'))

export function setWorkspace(next: Workspace) {
  if (next === now) return
  now = next
  forgetClosedBrowserAddresses(next)
  store(next)
  listeners.forEach((listener) => listener())
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

export const useWorkspaceState = () => useSyncExternalStore(subscribe, getWorkspace)
export const hasSplits = () => isSplit(getWorkspace())
