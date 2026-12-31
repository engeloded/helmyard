import { closeBrowserPane } from '@/api/browser'
import { frameName, IN_PANE } from './pane'
import { focusedPane } from './state'
import { getWorkspace } from './store'

const pageKeys = new Map<string, string>()
const storageKey = (name: string) => `browser-page:${name}`
const valid = /^[A-Za-z0-9_-]{32}$/

function readKey(name: string) {
  try {
    const value = sessionStorage.getItem(storageKey(name))
    if (value && valid.test(value)) return value
  } catch {
    // Storage can be disabled. The key still lives for this document.
  }
  return pageKeys.get(name)
}

/** A logical workspace pane keeps its key when its viewer unmounts or moves into a frame. */
export function browserPaneID() {
  const name = IN_PANE ? window.name : frameName(focusedPane(getWorkspace()))
  const existing = readKey(name)
  if (existing) return existing
  const bytes = crypto.getRandomValues(new Uint8Array(24))
  const key = btoa(String.fromCharCode(...bytes)).replaceAll('+', '-').replaceAll('/', '_')
  pageKeys.set(name, key)
  try {
    sessionStorage.setItem(storageKey(name), key)
  } catch {
    // The key remains in the current document.
  }
  return key
}

export function releaseBrowserPane(id: number) {
  const name = frameName(id)
  const key = readKey(name)
  if (!key) return
  pageKeys.delete(name)
  try {
    sessionStorage.removeItem(storageKey(name))
  } catch {
    // The document's copy was removed above.
  }
  // A disconnected daemon will reclaim the page using its idle timer.
  void closeBrowserPane(key).catch(() => {})
}
