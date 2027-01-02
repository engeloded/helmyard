import { useCallback, useEffect, useRef, useState } from 'react'
import { applyTasks, lookTasks } from '@/api/tasks'
import type { BoardRead, TaskLook, TaskPlan } from '@/api/tasks'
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
export function useTaskPlan({ project, id, origin }: BoardRead, plan: TaskPlan | null, onChanged: () => Promise<unknown>) {
  const now = plan ? JSON.stringify(plan) : ''
  const [seen, setSeen] = useState<Seen | null>(null)
  const [round, setRound] = useState(0)
  const [pending, setPending] = useState(false)
  const [isLate, setLate] = useState(false)
  /** Stops the look that is on its way. */
  const stop = useRef(() => {})
  const changed = useRef(onChanged)
  changed.current = onChanged

  useEffect(() => {
    setLate(false)
    // Also for a plan that was looked at before: the board can be another one by now.
    setSeen(null)
    if (!now) return
    let isOver = false
    const timer = setTimeout(async () => {
      try {
        const look = await lookTasks({ project, id }, JSON.parse(now) as TaskPlan)
        if (!isOver) setSeen({ of: now, look })
      } catch (failure) {
        if (!isOver) setSeen({ of: now, error: errorMessage(failure) })
      }
    }, LOOK_MS)
    stop.current = () => {
      isOver = true
      clearTimeout(timer)
    }
    return stop.current
  }, [project, id, now, round])

  const current = now && seen?.of === now ? seen : null
  const look = current?.look
  /** Resolves to what was done, or to null with the reason in `error` or `isLate`. */
  const apply = useCallback(async (): Promise<TaskLook | null> => {
    if (!look?.code) return null
    // It would put its answer over what becomes of this.
    stop.current()
    setPending(true)
    setLate(false)
    try {
      const done = await applyTasks({ project, id, origin }, JSON.parse(now) as TaskPlan, look.code, look.active.map(({ key }) => key))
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
  }, [project, id, origin, now, look])
  const again = useCallback(() => {
    setSeen(null)
    setRound((last) => last + 1)
  }, [])
  return { look, error: current?.error ?? '', isLooking: Boolean(now) && !current, pending, isLate, apply, again }
}
