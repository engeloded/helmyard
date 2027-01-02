import { useSyncExternalStore } from 'react'
import { useBlocker } from '@tanstack/react-router'
import type { LineStore } from '@/lib/tasks/lines'
import { useUnsaved } from '@/lib/workspace/edits'
import type { NewTask } from './NewTaskDialog'
import { LoseTextDialog } from './TaskQuestions'

/** Asks before the page goes with what it keeps beyond one ticket: lines that were not saved, and a
 *  new ticket that is not made. */
export function UnsavedTasks({ lines, draft }: { lines: LineStore; draft: NewTask }) {
  const hasLines = useSyncExternalStore(lines.subscribe, lines.hasUnsaved)
  const hasDraft = Object.values(draft).some((values) => values.some((value) => value.trim() !== ''))
  const isDirty = hasLines || hasDraft
  useUnsaved(isDirty, '/tasks?')
  const leaving = useBlocker({
    // Asked at that moment: leaving a line saves it, which the page is not drawn for yet.
    shouldBlockFn: ({ current, next }) => (hasDraft || lines.hasUnsaved()) && next.pathname !== current.pathname && next.pathname !== '/login',
    enableBeforeUnload: () => isDirty,
    // One that is there makes each step wait, also where there is nothing to lose.
    disabled: !isDirty,
    withResolver: true,
  })
  return leaving.status === 'blocked' ? <LoseTextDialog what="What you typed in Tasks" onLeave={leaving.proceed} onStay={leaving.reset} /> : null
}
