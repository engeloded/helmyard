import { pathOf } from './address'
import type { Workspace } from './state'

export const isBrowserPage = (href: string) => /^\/browser\/?$/.test(pathOf(href))

export function webAddress(text: string): URL | null {
  const address = text.trim()
  if (!/^https?:\/\//i.test(address)) return null
  try {
    const url = new URL(address)
    return !url.username && !url.password ? url : null
  } catch {
    return null
  }
}

// A frame can be remounted when the window is resized. Keep its last submitted address
// in window memory by pane, outside the workspace layout, history, and browser storage.
const addresses = new Map<number, string>()

export const browserAddress = (pane: number) => addresses.get(pane)

export function setBrowserAddress(pane: number, url: string) {
  const address = webAddress(url)
  if (address && address.origin !== window.location.origin) addresses.set(pane, address.href)
}

export function forgetClosedBrowserAddresses(ws: Workspace) {
  for (const pane of addresses.keys()) {
    if (!isBrowserPage(ws.panes[pane]?.href ?? '')) addresses.delete(pane)
  }
}
