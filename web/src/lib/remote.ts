// What the pages work out about the remote access.

import type { RemoteWay } from '@/api/remote'

/** A code is good for this long. */
export const CODE_GOOD_MS = 10 * 60_000

/** In fours, to read it off one screen and type it on another. The login takes the spaces. */
export const groupCode = (code: string) => code.match(/.{1,4}/g)?.join(' ') ?? ''

/** When the code ends, by this device's clock. One that is set wrong would call a new code
 *  expired, or count for hours. */
export function codeEnds(expiresAt: string, now: number): number {
  const left = Date.parse(expiresAt) - now
  return now + (left > 0 && left <= CODE_GOOD_MS ? left : CODE_GOOD_MS)
}

/** Minutes and seconds, such as 9:05. */
export function countdown(ms: number): string {
  const seconds = Math.max(0, Math.ceil(ms / 1000))
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}

/** The way that an address of the Settings names, to open its guided steps. */
export function wayOf(search: object): RemoteWay | undefined {
  const way = 'way' in search ? search.way : undefined
  return way === 'tailscale' || way === 'cloudflare' || way === 'other' ? way : undefined
}

export const isHttps = (origin: string) => origin.toLowerCase().startsWith('https://')

/** The daemon leaves an address that it has closed out of those in force. */
export const isClosed = (status: { warning?: string; origin: string; origins: string[] }) =>
  Boolean(status.warning) && !status.origins.some((one) => one.toLowerCase() === status.origin.toLowerCase())

/** What the daemon says after a colon, on its own. */
export const sentence = (says: string) => `${says.charAt(0).toUpperCase()}${says.slice(1)}.`
