/** Another Helmyard. The app only links to it. */
export interface OtherServer {
  name: string
  /** Its origin. */
  url: string
}

/** What a link to another server has: it takes over this window, and the other learns nothing of this one. */
export const away = { rel: 'noreferrer' } as const

/** openServer goes there as a click on such a link does, since location.assign would say where from. */
export const openServer = (url: string) => Object.assign(document.createElement('a'), { href: url, ...away }).click()
