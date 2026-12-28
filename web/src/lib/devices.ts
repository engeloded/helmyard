import type { Login } from '@/api/types'
import { plural } from './plural'

const HOUR = 3_600_000

/** When a login was used. The server writes that down once an hour at most, so nothing here is
 *  finer than an hour. */
export function usedWords({ active, last_used_at }: Login, now = Date.now()): string {
  if (active) return 'Active now'
  const hours = Math.floor((now - Date.parse(last_used_at)) / HOUR)
  if (!(hours >= 1)) return 'Used in the last hour or so'
  if (hours < 48) return `Used about ${plural(hours, 'hour')} ago`
  return `Used ${plural(Math.floor(hours / 24), 'day')} ago`
}

const rank = (login: Login) => (login.current ? 2 : login.active ? 1 : 0)

/** This device first, then the ones that are connected, then by last use. */
export const sortLogins = (logins: Login[]): Login[] =>
  [...logins].sort((a, b) => rank(b) - rank(a) || Date.parse(b.last_used_at) - Date.parse(a.last_used_at))
