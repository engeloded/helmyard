import type { ProjectFolder } from '@/api/projects'
import type { ListServer } from './useSessionSource'
import { browserChoice } from '@/lib/browserChoice'
import { NO_PROJECT } from '@/lib/sessionOrder'

const ALL = '*'
export const filterChoice = browserChoice<string>('sessionbay-server-filter', ALL, () => true)

/** useServerFilter is the server whose sessions the list shows, null for all. One that is gone hides
 *  nothing. */
export function useServerFilter(servers: ListServer[]) {
  const kept = filterChoice.use()
  const filter = servers.length > 1 && servers.some(({ key }) => key === kept) ? kept : null
  return { filter, setFilter: (server: string | null) => filterChoice.set(server ?? ALL) }
}

export const projectChoice = browserChoice<string>('sessionbay-project-filter', ALL, () => true)

/** The names to choose from: one for all servers that have a project of that name. With fewer than two
 *  there is nothing to choose. */
export function projectNames(projects: ProjectFolder[] = []): string[] {
  const names = [...new Set(projects.map(({ name }) => name))]
  return names.length > 1 ? names : []
}

/** useProjectFilter is the project whose sessions the list shows, NO_PROJECT for those of none, null for
 *  all. One that is gone hides nothing. */
export function useProjectFilter(names: string[]) {
  const kept = projectChoice.use()
  const filter = names.includes(kept) || (names.length > 0 && kept === NO_PROJECT) ? kept : null
  return { filter, setFilter: (project: string | null) => projectChoice.set(project ?? ALL) }
}
