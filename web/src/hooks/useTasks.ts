import { useCallback, useEffect, useRef, useState } from 'react'
import { getTask, getTaskBoards, getTaskHistory, getTaskProjects, getTasks } from '@/api/tasks'
import type { BoardAt, TaskBoard, TaskBoards, TaskDetail, TaskHistory, TaskListing, TaskProject, TaskQuery } from '@/api/tasks'
import { errorMessage } from '@/lib/errorMessage'
import { isSameOrigin, useAllEnds } from '@/lib/tasks/origins'

/** How soon the tickets are read again while the source is still being asked. */
export const LOADING_POLL_MS = 2000

// What reads of one project is used inside an OfProject, so nothing that was read from another source stays.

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

/** The projects that have tickets. They change only with a restart of the daemon, as the source of one does. */
export function useTaskProjects() {
  const { data, error, ask } = useAnswer<TaskProject[]>('projects', String(useAllEnds()), getTaskProjects)
  return { projects: data, error, again: ask }
}

/** The source of a project and its boards. Without a project nothing is asked. A problem can pass, as with a source that
 *  is slow after a restart: the board then stays as it was read last, with what is open on it, and tells the problem. */
export function useTaskBoards(project: string | undefined, stamp: string) {
  const good = useRef(new Map<string, TaskBoard>())
  const asLastGood = (board: TaskBoard): TaskBoard => {
    const last = good.current.get(idOf(board))
    if (board.problem) return last && isSameOrigin(last.origin, board.origin) ? { ...last, passing: board.problem } : board
    good.current.set(idOf(board), board)
    return board
  }
  // Also when a board that is not open here is another one now: a write sends the origin that is read here.
  const { data, error, ask } = useAnswer<TaskBoards>(project ?? '', `${stamp} ${useAllEnds()}`, async () => {
    const told = await getTaskBoards(project!)
    return { ...told, boards: told.boards.map(asLastGood) }
  })
  return { told: data, error, again: ask }
}

/** The tickets of a board, read again while the source has not answered yet. */
export function useTaskList(query: TaskQuery | undefined, stamp: string) {
  const { data: list, error, ask, answered } = useAnswer<TaskListing>(query ? idOf(query.board, query.closed ?? false, query.q ?? '') : '', stamp, (fresh) => getTasks(query!, fresh))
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
  const { data, error, ask } = useAnswer<TaskDetail>(board && key ? idOf(board, key) : '', stamp, () => getTask(board!, key!))
  return { task: data, error, reread: ask }
}

export function useTaskHistory(board: BoardAt, key: string, stamp: string) {
  const { data, error, ask } = useAnswer<TaskHistory>(idOf(board, key), stamp, () => getTaskHistory(board, key))
  return { history: data, error, again: ask }
}
