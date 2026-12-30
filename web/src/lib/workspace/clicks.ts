import { isPage } from './address'
import { openPageAt } from './ask'

// A touch hold can consume a link's pointer click before any navigation listener runs.
export const linksSuppressingPointerClicks = new WeakSet<HTMLAnchorElement>()

/** Has a click with Ctrl or Cmd on a link of the app open a tab of the app, and one with Shift a window.
 *  With `isWindow`, the page around the panes, a plain click opens the page in the pane in use. */
export function hearClicks(isWindow: boolean): () => void {
  const onClick = (event: MouseEvent) => {
    if (event.defaultPrevented || event.button !== 0 || event.altKey) return
    const link = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[href]') : null
    if (!link || (link.target && link.target !== '_self') || link.hasAttribute('download') || link.getAttribute('href')?.startsWith('#')) return
    if (event.detail > 0 && linksSuppressingPointerClicks.has(link)) return
    const { origin, pathname, search, hash } = new URL(link.href)
    const href = pathname + search + hash
    if (origin !== window.location.origin || !isPage(href)) return
    // The browser opens the window itself, with all that belongs to one.
    if (event.shiftKey) return openPageAt({ href, place: 'window', opened: true })
    const isTab = event.ctrlKey || event.metaKey
    if (!isTab && !isWindow) return
    event.preventDefault()
    openPageAt({ href, place: isTab ? 'tab' : 'here' })
  }
  document.addEventListener('click', onClick, true)
  return () => document.removeEventListener('click', onClick, true)
}
