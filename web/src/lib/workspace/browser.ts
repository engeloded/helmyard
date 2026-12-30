import { pathOf } from './address'

const isBrowser = (href: string) => /^\/browser\/?$/.test(pathOf(href))

// The first split moves the standalone page into a frame. Pass its address once, only to
// the pane that replaces it. The workspace layout, history and storage hold only /browser.
let standalone = ''
let pending: { pane: number; url: string } | undefined

export function setStandaloneBrowserAddress(url: string) {
  standalone = url
}

export function handoffBrowserAddress(pane: number, href: string) {
  pending = standalone && isBrowser(href) ? { pane, url: standalone } : undefined
}

export function takeBrowserAddress(pane: number, shown: string, wanted: string): string | undefined {
  if (pending?.pane !== pane) return undefined
  const { url } = pending
  pending = undefined
  return isBrowser(shown) && isBrowser(wanted) ? url : undefined
}
