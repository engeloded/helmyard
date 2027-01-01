import { useSyncExternalStore } from 'react'
import type { RouterHistory } from '@tanstack/history'
import { isPage } from './address'

// The browser's Back may change another frame. Keep the addresses that this frame actually showed.
const KEEP = 50
let pages: readonly string[] = []
const listeners = new Set<() => void>()
const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}
export const usePaneHistory = () => useSyncExternalStore(subscribe, () => pages)

function setPages(next: readonly string[]) {
  pages = next
  listeners.forEach((listener) => listener())
}

export function watchPaneHistory(history: RouterHistory) {
  setPages([history.location.href])
  return history.subscribe(({ location: { href, state }, action: { type } }) => {
    if (!isPage(href) || pages.at(-1) === href) return
    if (type === 'PUSH') {
      setPages([...pages.slice(1 - KEEP), href])
      return
    }
    if (type === 'REPLACE' && state.paneBack !== href) {
      setPages([...pages.slice(0, -1), href])
      return
    }
    // A local Back replaces its entry. The browser can also step to an entry of this frame.
    const earlier = pages.lastIndexOf(href)
    setPages(earlier === -1 ? [href] : pages.slice(0, earlier + 1))
  })
}
