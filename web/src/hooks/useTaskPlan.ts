import { useCallback, useEffect, useRef, useState } from 'react'
import { applyTasks, lookTasks } from '@/api/client'
import type { TaskLook, TaskPlan } from '@/api/tasks'
import { errorMessage } from '@/lib/errorMessage'
import { failureText, isRefusal } from './useTaskChanges'

/** How long after the last key a plan is looked at. */
const LOOK_MS = 400

interface Seen {
  /** The plan that it is about. */
  of: string
  look?: TaskLook
  error?: string
}

/** useTaskPlan looks at what a plan would do while it is being made, and has it done. Only what
 *  was shown can happen: any other plan, and a board that has changed, need a new look. */
export function useTaskPlan(board: string, plan: TaskPlan | null, onChanged: () => Promise<unknown>) {
  const now = plan ? JSON.stringify(plan) : ''
  const [seen, setSeen] = useState<Seen | null>(null)
  const [round, setRound] = useState(0)
  const [pending, setPending] = useState(false)
  const [isLate, setLate] = useState(false)
  const changed = useRef(onChanged)
  changed.current = onChanged

  useEffect(() => {
    setLate(false)
    if (!now) return
    let isOver = false
    const timer = setTimeout(async () => {
      try {
        const look = await lookTasks(board, JSON.parse(now) as TaskPlan)
        if (!isOver) setSeen({ of: now, look })
      } catch (failure) {
        if (!isOver) setSeen({ of: now, error: errorMessage(failure) })
      }
    }, LOOK_MS)
    return () => {
      isOver = true
      clearTimeout(timer)
    }
  }, [board, now, round])

  const current = now && seen?.of === now ? seen : null
  const look = current?.look
  /** Resolves to what was done, or to null with the reason in `error` or `isLate`. */
  const apply = useCallback(async (): Promise<TaskLook | null> => {
    if (!look?.code) return null
    setPending(true)
    setLate(false)
    try {
      const done = await applyTasks(board, JSON.parse(now) as TaskPlan, look.code, look.active.map(({ key }) => key))
      if (done.done) {
        await changed.current()
        return done
      }
      setSeen({ of: now, look: done })
      setLate(true)
    } catch (failure) {
      // Without the look nothing can be sent a second time by a slip.
      setSeen({ of: now, error: failureText(failure) })
      if (!isRefusal(failure)) await changed.current()
    } finally {
      setPending(false)
    }
    return null
  }, [board, now, look])
  const again = useCallback(() => {
    setSeen(null)
    setRound((last) => last + 1)
  }, [])
  return { look, error: current?.error ?? '', isLooking: Boolean(now) && !current, pending, isLate, apply, again }
}
