import type { ListServer } from './useSessionSource'
import { browserChoice } from '@/lib/browserChoice'

const ALL = '*'
export const filterChoice = browserChoice<string>('sessionbay-server-filter', ALL, () => true)

/** useServerFilter is the server whose sessions the list shows, null for all. One that is gone hides
 *  nothing. */
export function useServerFilter(servers: ListServer[]) {
  const kept = filterChoice.use()
  const filter = servers.length > 1 && servers.some(({ key }) => key === kept) ? kept : null
  return { filter, setFilter: (server: string | null) => filterChoice.set(server ?? ALL) }
}
