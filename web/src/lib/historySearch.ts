import { isServerKey } from './serverRef'
import { SEARCH_MAX_LENGTH } from './sessionsSearch'

export const HISTORY_SHOWS = ['all', 'live', 'ended'] as const
export type HistoryShow = (typeof HISTORY_SHOWS)[number]

/** What the history keeps in its address. What is left out has its default. */
export interface HistorySearch {
  q?: string
  /** From 2 on. */
  page?: number
  show?: Exclude<HistoryShow, 'all'>
  agent?: string
  folder?: string
  /** The chosen server. Empty means this one explicitly. */
  server?: string
}

const text = (value: unknown, max: number) => (typeof value === 'string' || typeof value === 'number' ? String(value).trim().slice(0, max) : '')

/** parseHistorySearch keeps what is valid in an address and drops the rest. */
export function parseHistorySearch(raw: Record<string, unknown>): HistorySearch {
  const q = text(raw.q, SEARCH_MAX_LENGTH)
  const agent = text(raw.agent, 100)
  const folder = text(raw.folder, 4096)
  const server = text(raw.server, 100)
  const page = Number(raw.page)
  return {
    ...(q && { q }),
    ...(Number.isInteger(page) && page > 1 && { page }),
    ...((raw.show === 'live' || raw.show === 'ended') && { show: raw.show }),
    ...(agent && { agent }),
    ...(folder.startsWith('/') && { folder }),
    ...((raw.server === '' || isServerKey(server)) && { server }),
  }
}
