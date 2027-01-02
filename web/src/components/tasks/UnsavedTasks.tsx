import { useEffect, useRef, useSyncExternalStore } from 'react'
import { useBlocker } from '@tanstack/react-router'
import type { LineStore } from '@/lib/tasks/lines'
import { isReloading, useTyped } from '@/lib/tasks/origins'
import { useUnsaved } from '@/lib/workspace/edits'
import type { NewTask } from './NewTaskDialog'
import { LoseTextDialog } from './TaskQuestions'

/** How long leaving waits for a line that is being saved, before it asks. */
const SAVE_MS = 10_000

/** Asks before the page goes with what was written on it: lines that were not saved, text of the open
 *  ticket, and new tickets that are not made. A line that is only being left is saved first. */
export function UnsavedTasks({ lines, drafts, isAsking }: { lines: LineStore; drafts: Record<string, NewTask>; isAsking: boolean }) {
  const hasLines = useSyncExternalStore(lines.subscribe, lines.hasUnsaved)
  const hasText = useSyncExternalStore(lines.subscribe, lines.hasText)
  const hasDraft = Object.values(drafts).some((draft) => Object.values(draft).some((values) => values.some((value) => value.trim() !== '')))
  const isKept = hasLines || hasDraft
  useUnsaved(isKept, '/tasks?')
  // A draft is kept by [project, board].
  useTyped(() => [
    ...lines.typed(),
    ...Object.entries(drafts).flatMap(([at, draft]) =>
      Object.entries(draft)
        .filter(([, values]) => values.some((value) => value.trim() !== ''))
        .map(([field, values]) => ({ project: (JSON.parse(at) as string[])[0], label: `New ticket, ${field}`, text: values.join(', ') })),
    ),
  ])
  // As it is after the wait, not before.
  const now = useRef({ hasDraft, isAsking })
  now.current = { hasDraft, isAsking }
  const leaving = useBlocker({
    shouldBlockFn: async ({ current, next }) => {
      if (next.pathname === current.pathname || next.pathname === '/login') return false
      // Leaving a line saves it. Done here, as a dialog would take the focus and save it while it asks.
      if (lines.hasUnsaved() && document.activeElement instanceof HTMLInputElement) document.activeElement.blur()
      // The page stays meanwhile, so that it can show a question or a failure.
      await lines.settled(SAVE_MS, () => now.current.isAsking)
      return now.current.hasDraft || lines.hasText() || lines.hasUnsaved()
    },
    enableBeforeUnload: () => isKept && !isReloading(),
    // One that is there makes each step wait, also where there is nothing to lose.
    disabled: !isKept && !hasText,
    withResolver: true,
  })
  // A save that took longer can come through while it asks: then there is nothing left to lose.
  const { status, proceed } = leaving
  useEffect(() => {
    if (status === 'blocked' && !isKept && !hasText) proceed()
  }, [status, proceed, isKept, hasText])
  return leaving.status === 'blocked' ? <LoseTextDialog what="What you wrote in Tasks" onLeave={leaving.proceed} onStay={leaving.reset} /> : null
}
