// What stands in front of Helmyard, such as Cloudflare Access, can have a sign-in of its own that ends while
// the app is open. Only a real page load leads back to it: a request of the app cannot.

const STORAGE_KEY = 'helmyard-front-sign-in'
const AGAIN_MS = 60_000
/** With it the address is none that the service worker has kept, so the request reaches what is in front. */
const PARAM = 'sign-in'

/** Loads the page anew, so that the sign-in in front takes over. Not again within a minute: if it does not
 *  help, the app stays and says that Helmyard is away. */
export function openFrontSignIn(load: (address: string) => void = (address) => window.location.replace(address)): void {
  const now = Date.now()
  if (now - Number(sessionStorage.getItem(STORAGE_KEY)) < AGAIN_MS) return
  sessionStorage.setItem(STORAGE_KEY, String(now))
  const address = new URL(window.location.href)
  address.searchParams.set(PARAM, '1')
  load(address.href)
}
