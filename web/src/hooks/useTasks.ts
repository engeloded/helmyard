import { useCallback, useEffect, useRef, useState } from 'react'
import { getTask, getTaskBoards, getTaskHistory, getTaskProjects, getTasks } from '@/api/tasks'
import type { BoardAt, TaskBoards, TaskDetail, TaskHistory, TaskListing, TaskProject, TaskQuery } from '@/api/tasks'
import { errorMessage } from '@/lib/errorMessage'
import { useOriginChanges } from '@/lib/tasks/origins'

/** How soon the tickets are read again while the source is still being asked. */
export const LOADING_POLL_MS = 2000

interface Answer<T> {
  of: string
  data?: T
  error: string | null
}

/** The last answer for `of`, read again when `stamp` changes. An old answer stays while a new one is
 *  on its way, but never under another `of`. "" reads nothing. */
function useAnswer<T>(of: string, stamp: string, read: (again: boolean) => Promise<T>) {
  const [answer, setAnswer] = useState<Answer<T>>({ of, error: null })
  const latest = useRef({ of, read })
  latest.current = { of, read }
  // Answers can come out of order: only the latest question counts.
  const asked = useRef(0)
  const ask = useCallback(
    async (again = false) => {
      // Somebody can still hold this after the page went on to something else.
      if (!of || latest.current.of !== of) return
      const mine = ++asked.current
      try {
        const data = await latest.current.read(again)
        if (mine === asked.current) setAnswer({ of, data, error: null })
      } catch (failure) {
        if (mine === asked.current) setAnswer((last) => ({ of, data: last.of === of ? last.data : undefined, error: errorMessage(failure) }))
      }
    },
    [of],
  )
  useEffect(() => {
    const questions = asked
    void ask()
    return () => void ++questions.current
  }, [ask, stamp])
  // `answered` is new with every answer, also with one that says the same as the last.
  return { ...(answer.of === of ? answer : { data: undefined, error: null }), ask, answered: answer }
}

/** Names a board, and what is asked about it. */
const idOf = ({ project, id }: BoardAt, ...more: unknown[]) => JSON.stringify([project, id, ...more])

/** The projects that have tickets. They change only with a restart of the daemon. */
export function useTaskProjects() {
  const { data, error, ask } = useAnswer<TaskProject[]>('projects', '', getTaskProjects)
  return { projects: data, error, again: ask }
}

/** The source of a project and its boards. Without a project nothing is asked. */
export function useTaskBoards(project: string | undefined, stamp: string) {
  // With another origin nothing that was read before is shown.
  const origin = useOriginChanges(project)
  const { data, error, ask } = useAnswer<TaskBoards>(project ? `${origin} ${project}` : '', stamp, () => getTaskBoards(project!))
  return { told: data, error, again: ask }
}

/** The tickets of a board, read again while the source has not answered yet. */
export function useTaskList(query: TaskQuery | undefined, stamp: string) {
  const origin = useOriginChanges(query?.board.project)
  const { data: list, error, ask, answered } = useAnswer<TaskListing>(query ? idOf(query.board, origin, query.closed ?? false, query.q ?? '') : '', stamp, (fresh) => getTasks(query!, fresh))
  const [asking, setAsking] = useState(false)
  // After a failed reading too: else one of them would end the asking.
  useEffect(() => {
    if (!list?.loading) return
    const timer = setTimeout(() => void ask(), LOADING_POLL_MS)
    return () => clearTimeout(timer)
  }, [list, answered, ask])
  const refresh = useCallback(async () => {
    setAsking(true)
    await ask(true)
    setAsking(false)
  }, [ask])
  return { list, error, refresh, asking, reread: ask }
}

/** One ticket with all that its panel shows. */
export function useTask(board: BoardAt | undefined, key: string | undefined, stamp: string) {
  const origin = useOriginChanges(board?.project)
  const { data, error, ask } = useAnswer<TaskDetail>(board && key ? idOf(board, origin, key) : '', stamp, () => getTask(board!, key!))
  return { task: data, error, reread: ask }
}

export function useTaskHistory(board: BoardAt, key: string, stamp: string) {
  const origin = useOriginChanges(board.project)
  const { data, error, ask } = useAnswer<TaskHistory>(idOf(board, origin, key), stamp, () => getTaskHistory(board, key))
  return { history: data, error, again: ask }
}
