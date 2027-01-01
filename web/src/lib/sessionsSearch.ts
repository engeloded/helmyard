import type { HistorySearch } from './historySearch'

/** The daemon refuses a longer search text. */
export const SEARCH_MAX_LENGTH = 200

/** An explicit fleet view in a roster address, independent of the saved sidebar filter. */
export const ALL_ROSTER_SERVERS = 'all'

/** Where an address of the home page leads that is from before the history had a page of its own,
 *  undefined for one that is the home page's still. */
export function movedToHistory(raw: Record<string, unknown>): HistorySearch | undefined {
  const q = typeof raw.q === 'string' || typeof raw.q === 'number' ? String(raw.q).trim().slice(0, SEARCH_MAX_LENGTH) : ''
  if (q) return { q }
  return raw.tab === 'ended' ? { show: 'ended' } : undefined
}
