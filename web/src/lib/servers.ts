/** Another Helmyard. The app only links to it. */
export interface OtherServer {
  name: string
  /** Its origin. */
  url: string
}

/** What a link to another server has: it opens beside this page and learns nothing of it. */
export const newTab = { target: '_blank', rel: 'noopener noreferrer' } as const

export const openServer = (url: string) => void window.open(url, '_blank', 'noopener,noreferrer')
