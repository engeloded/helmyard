import { useCallback, useEffect, useRef, useState } from 'react'
import { getTask, getTaskBoards, getTaskHistory, getTasks } from '@/api/client'
import type { TaskBoards, TaskDetail, TaskHistory, TaskListing, TaskQuery } from '@/api/tasks'
import { errorMessage } from '@/lib/errorMessage'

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
  return { ...(answer.of === of ? answer : { data: undefined, error: null }), ask }
}

/** The source and its boards. */
export function useTaskBoards(stamp: string) {
  const { data, error, ask } = useAnswer<TaskBoards>('boards', stamp, getTaskBoards)
  return { told: data, error, again: ask }
}

/** The tickets of a board, read again while the source has not answered yet. */
export function useTaskList(query: TaskQuery | undefined, stamp: string) {
  const { data: list, error, ask } = useAnswer<TaskListing>(query ? JSON.stringify([query.board, query.closed ?? false, query.q ?? '']) : '', stamp, (fresh) => getTasks(query!, fresh))
  const [asking, setAsking] = useState(false)
  useEffect(() => {
    if (!list?.loading) return
    const timer = setTimeout(() => void ask(), LOADING_POLL_MS)
    return () => clearTimeout(timer)
  }, [list, ask])
  const refresh = useCallback(async () => {
    setAsking(true)
    await ask(true)
    setAsking(false)
  }, [ask])
  return { list, error, refresh, asking, reread: ask }
}

/** One ticket with all that its panel shows. */
export function useTask(board: string | undefined, key: string | undefined, stamp: string) {
  const { data, error, ask } = useAnswer<TaskDetail>(board && key ? JSON.stringify([board, key]) : '', stamp, () => getTask(board!, key!))
  return { task: data, error, reread: ask }
}

export function useTaskHistory(board: string, key: string, stamp: string) {
  const { data, error, ask } = useAnswer<TaskHistory>(JSON.stringify([board, key]), stamp, () => getTaskHistory(board, key))
  return { history: data, error, again: ask }
}
