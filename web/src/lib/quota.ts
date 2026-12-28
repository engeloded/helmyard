import type { QuotaWindow } from '@/api/types'

const WINDOWS = { five_hour: '5h', weekly: 'week' } as const

/** The windows that still count: one that has started anew since it was written says nothing. */
const current = (quota: QuotaWindow[] | undefined, now: Date) => (quota ?? []).filter(({ until }) => !until || new Date(until) > now)

/** One window in a few characters. It is never rounded up to all of it. */
const part = ({ window, used_percent }: QuotaWindow) => `${window ? WINDOWS[window] : 'quota'} ${Math.floor(used_percent)}%`

/** quotaParts says of each window how much of it is used; with `fullest`, only of that one. */
export function quotaParts(quota: QuotaWindow[] | undefined, now = new Date(), fullest = false): string[] {
  const windows = current(quota, now)
  return (fullest ? [...windows].sort((a, b) => b.used_percent - a.used_percent).slice(0, 1) : windows).map(part)
}
