// What stands in front of SessionBay, such as Cloudflare Access, can have a sign-in of its own that ends while
// the app is open. Only a real page load leads back to it: a request of the app cannot.

import { IN_PANE } from './workspace/pane'

const STORAGE_KEY = 'sessionbay-front-sign-in'
const AGAIN_MS = 60_000
/** With it the address is none that the service worker has kept, so the request reaches what is in front. */
const PARAM = 'sign-in'

/** Takes the mark out of the address again once the page is there, before anything reads the address. */
export function clearFrontSignIn(): void {
  const address = new URL(window.location.href)
  if (!address.searchParams.has(PARAM)) return
  address.searchParams.delete(PARAM)
  window.history.replaceState(window.history.state, '', address)
}

/** The page of the whole window: a sign-in in front lets no frame hold it. */
const topPage = () => (IN_PANE ? window.parent : window).location

/** Loads the page anew, so that the sign-in in front takes over. Not again within a minute: if it does not
 *  help, the app stays and says that SessionBay is away. */
export function openFrontSignIn(load: (address: string) => void = (address) => topPage().replace(address)): void {
  const now = Date.now()
  if (now - Number(sessionStorage.getItem(STORAGE_KEY)) < AGAIN_MS) return
  sessionStorage.setItem(STORAGE_KEY, String(now))
  const address = new URL(topPage().href)
  address.searchParams.set(PARAM, '1')
  load(address.href)
}
