import type { UsageLimit } from '@/api/types'

const DAY_MS = 24 * 60 * 60 * 1000

/** A time of day, with the weekday when it is not today, and the date when it is far away. */
function shortTime(at: Date, now: Date): string {
  const time: Intl.DateTimeFormatOptions = { hour: '2-digit', minute: '2-digit' }
  if (at.toDateString() === now.toDateString()) return at.toLocaleTimeString(undefined, time)
  const far = at.getTime() - now.getTime() >= 6 * DAY_MS
  return at.toLocaleString(undefined, { ...time, weekday: 'short', ...(far && { day: 'numeric', month: 'short' }) })
}

/** What a usage limit did to a session, in a few words. After the reset the agent still stands
 *  still, until the user tells it to go on. */
export function pauseLabel({ rate, until }: UsageLimit, now = new Date()): string {
  if (rate) return 'stopped by a rate limit'
  if (!until) return 'paused by a usage limit'
  const at = new Date(until)
  return at > now ? `paused until ${shortTime(at, now)}` : 'usage limit has reset'
}

const WINDOWS = { five_hour: '5-hour', weekly: 'weekly' } as const

/** The same in a sentence that says what to do. */
export function pauseText(limit: UsageLimit, now = new Date()): string {
  if (limit.rate) return 'Stopped by a rate limit.'
  const which = limit.window ? `its ${WINDOWS[limit.window]} usage limit` : 'a usage limit'
  if (!limit.until) return `Paused by ${which}.`
  const at = new Date(limit.until)
  return at > now ? `Paused by ${which} until ${shortTime(at, now)}.` : `Stopped by ${which}, which has reset. Tell it to go on.`
}

/** And at the message box, before something is sent that the agent cannot answer yet. */
export function pausedText(limit: UsageLimit, now = new Date()): string {
  if (limit.rate) return `${pauseText(limit, now)} Tell it to go on.`
  const reset = limit.until ? new Date(limit.until) : null
  if (reset && reset <= now) return pauseText(limit, now)
  return `${pauseText(limit, now)} The agent cannot answer ${reset ? 'before then' : 'until it resets'}.`
}
