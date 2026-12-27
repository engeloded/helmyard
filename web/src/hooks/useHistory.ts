import { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { getHistory } from '@/api/client'
import type { History, SessionListQuery, Snapshot } from '@/api/types'
import { parseHistorySearch, type HistorySearch } from '@/lib/historySearch'
import { homeStamp } from './useHome'
import { usePolled, type Polled } from './usePolled'

/** How long typing must pause before the search is sent. */
const SEARCH_DELAY_MS = 250
const EVERY_MS = 30_000

export const PAGE_SIZE = 25

/** useHistorySearch holds the search, the filters and the page of the history in its address.
 *  searchText is what the box shows, and becomes the search once typing pauses. */
export function useHistorySearch() {
  const search = parseHistorySearch(useSearch({ strict: false }) as Record<string, unknown>)
  const { q: query = '' } = search
  const navigate = useNavigate()
  const [searchText, setSearchText] = useState(query)
  // The last search this box knows, to tell its own from one that Back or a link brings.
  const knownQuery = useRef(query)

  /** Another search or filter starts at the first page. */
  const update = (change: Partial<HistorySearch>, replace = false) =>
    void navigate({ to: '/history', search: (last: Record<string, unknown>) => parseHistorySearch({ ...last, page: undefined, ...change }), replace })

  useEffect(() => {
    if (query === knownQuery.current) return
    knownQuery.current = query
    setSearchText(query)
  }, [query])

  useEffect(() => {
    const next = searchText.trim()
    if (next === query) return
    const timer = setTimeout(() => {
      knownQuery.current = next
      update({ q: next }, true)
    }, SEARCH_DELAY_MS)
    return () => clearTimeout(timer)
    // `update` is made anew on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searchText, query])

  return { search, searchText, setSearchText, update }
}

/** useHistory reads one page of the history, again when a session starts, ends or is changed here. */
export function useHistory({ q, page = 1, show, agent, folder, server = '' }: HistorySearch, snapshot: Snapshot | null, changes: number): Polled<History> {
  const query: SessionListQuery = {
    // Without either the daemon leaves the ended ones out.
    ...(show === 'ended' ? { state: 'dead' as const } : show !== 'live' && { include_dead: true }),
    ...(q && { q }),
    ...(agent && { agent }),
    ...(folder && { cwd: folder }),
    order: 'changed',
    page,
    limit: PAGE_SIZE,
  }
  return usePolled(`${server} ${JSON.stringify(query)}`, `${homeStamp(snapshot)} ${changes}`, EVERY_MS, () => getHistory(query, server))
}
