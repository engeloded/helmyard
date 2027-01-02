import { useMemo, useState } from 'react'
import { useSearch } from '@tanstack/react-router'
import type { BoardAt } from '@/api/tasks'
import { OfProject } from '@/components/tasks/OfProject'
import { useTaskProjects } from '@/hooks/useTasks'
import { typedIn } from '@/lib/tasks/fields'
import { lastProject } from '@/lib/tasks/lastProject'
import { LineStore } from '@/lib/tasks/lines'
import { useTyped } from '@/lib/tasks/origins'
import { parseTasksSearch } from '@/lib/tasks/search'
import { ProjectTickets, type Drafts } from './ProjectTickets'

/** The project and the board of a draft. */
const ofDraft = (at: string) => JSON.parse(at) as string[]

/** The tickets of a board, and the one that is open. The address has both. What is open for a board ends with its
 *  source, and here is only what was written for several of them. */
export function TasksPage() {
  const address = useSearch({ strict: false }) as Record<string, unknown>
  const search = useMemo(() => parseTasksSearch(address), [address])
  const all = useTaskProjects()
  const { projects } = all
  const [last] = useState(lastProject)
  // Two projects can have a board or a ticket of that name, and the last project would be a guess.
  const isVague = !search.project && Boolean(search.board || search.ticket) && (projects?.length ?? 0) > 1
  const project = search.project ? projects?.find(({ name }) => name === search.project) : isVague ? undefined : (projects?.find(({ name }) => name === last) ?? projects?.[0])
  const [typed] = useState(() => new LineStore())
  const [drafts, setDrafts] = useState<Drafts>({})
  useTyped(
    () => [...typed.typed(), ...Object.entries(drafts).flatMap(([at, draft]) => typedIn(draft).map((one) => ({ ...one, project: ofDraft(at)[0], board: ofDraft(at)[1] })))],
    (ended, board) => {
      typed.drop(ended, board)
      setDrafts((last) => Object.fromEntries(Object.entries(last).filter(([at]) => ofDraft(at)[0] !== ended || (board ?? ofDraft(at)[1]) !== ofDraft(at)[1])))
    },
  )
  // An address without a board shows the first one. It stays, also when another one comes before it.
  const [first, setFirst] = useState<BoardAt>()
  const shown = useMemo(() => (!search.board && project && first?.project === project.name ? { ...search, board: first.id } : search), [search, project, first])
  return (
    <OfProject name={project?.name} board={shown.board}>
      <ProjectTickets all={all} project={project} isVague={isVague} search={shown} onFirst={setFirst} typed={typed} drafts={drafts} setDrafts={setDrafts} />
    </OfProject>
  )
}
