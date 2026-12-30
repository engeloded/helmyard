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

/** The address bar also accepts a host and optional port, path, query, and fragment. */
export function enteredWebAddress(text: string): URL | null {
  const address = text.trim()
  if (/^https?:\/\//i.test(address)) return webAddress(address)
  if (!/^(?:\[[\da-f:.]+\]|[^:/\\?#\s@]+)(?::\d+)?(?:[/?#]|$)/i.test(address)) return null

  const url = webAddress(`https://${address}`)
  if (!url) return null
  const host = url.hostname.replace(/\.$/, '')
  const local = !host.includes('.') && !host.startsWith('[')
    || /\.(?:local|localhost)$/.test(host)
    || /^(?:10\.|127\.|169\.254\.|172\.(?:1[6-9]|2\d|3[01])\.|192\.168\.)\d+(?:\.\d+){1,2}$/.test(host)
    || host === '[::1]'
  return local ? webAddress(`http://${address}`) : url
}

export function isHelmyardHost(url: URL): boolean {
  return url.hostname.replace(/\.$/, '') === window.location.hostname.replace(/\.$/, '')
}

// A frame can be remounted when the window is resized. Keep its last submitted address
// in window memory by pane, outside the workspace layout, history, and browser storage.
const addresses = new Map<number, string>()

export const browserAddress = (pane: number) => addresses.get(pane)

export function setBrowserAddress(pane: number, url: string) {
  const address = webAddress(url)
  if (address && !isHelmyardHost(address)) addresses.set(pane, address.href)
}

export function forgetClosedBrowserAddresses(ws: Workspace) {
  for (const pane of addresses.keys()) {
    if (!isBrowserPage(ws.panes[pane]?.href ?? '')) addresses.delete(pane)
  }
}

// Only this trusted document is same-origin with Helmyard. Its nested frame can use its
// own storage and APIs. CSP limits frame navigation to the selected source and allows
// secure-scheme upgrades on that host.
export function previewDocument(url: string): string | undefined {
  const address = new URL(url)
  // URL host parsing accepts characters with special meaning in CSP. Only exact
  // DNS-style host sources (including IPv4) can be inserted into this policy.
  if (!/^[a-z0-9.-]+$/i.test(address.hostname) || isHelmyardHost(address)) return undefined
  const document = window.document.implementation.createHTMLDocument('')
  const policy = document.createElement('meta')
  policy.httpEquiv = 'Content-Security-Policy'
  policy.content = `default-src 'none'; frame-src ${address.origin}; style-src 'unsafe-inline'`
  document.head.append(policy)
  document.body.style.margin = '0'

  const preview = document.createElement('iframe')
  preview.title = 'Preview content'
  preview.sandbox.add('allow-scripts', 'allow-same-origin', 'allow-forms')
  preview.referrerPolicy = 'no-referrer'
  preview.src = address.href
  preview.style.cssText = 'display:block;width:100vw;height:100vh;border:0'
  document.body.append(preview)
  return '<!doctype html>' + document.documentElement.outerHTML
}
