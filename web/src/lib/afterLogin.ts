const STORAGE_KEY = 'sessionbay-after-login'

/** Only a page of this app: a whole address, or one that begins with //, would lead elsewhere. */
const isOwnPage = (path: string) => path.startsWith('/') && !path.startsWith('//') && path !== '/login'

export function rememberPage(path: string): void {
  if (isOwnPage(path)) sessionStorage.setItem(STORAGE_KEY, path)
}

/** The page the login took the user from, once; else the home page. */
export function takeRememberedPage(): string {
  const path = sessionStorage.getItem(STORAGE_KEY) ?? ''
  sessionStorage.removeItem(STORAGE_KEY)
  return isOwnPage(path) ? path : '/'
}
