import { useCallback, useRef, useState } from 'react'
import { changeTasks } from '@/api/client'
import type { TaskChange, TaskConflict, TaskOutcome } from '@/api/tasks'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** What the user has to answer before a change goes on. */
export type Asking =
  | { kind: 'conflict'; key: string; conflict: TaskConflict; answer: (writeMine: boolean) => void }
  | { kind: 'active'; keys: string[]; answer: (goOn: boolean) => void }

/** What became of a change of one ticket. "kept" is the user's own decision not to make it. */
export type Saved = { done: true } | { done: false; kept: true } | { done: false; kept?: false; error: string }

export const UNSURE = 'No answer came, so it may have happened or not. Look at it before you try again.'

const wordsOf = (outcome: TaskOutcome): string => (outcome.unsure ? [outcome.error, UNSURE].filter(Boolean).join(' ') : (outcome.error ?? 'It was not changed.'))

/** What one outcome says to the user, "" if it is done. */
export const outcomeText = (outcome: TaskOutcome): string => {
  if (outcome.done) return ''
  if (outcome.conflict) return `Somebody else changed it to "${outcome.conflict.now}".`
  if (outcome.confirm) return 'It is being worked on, so it was left as it is.'
  return wordsOf(outcome)
}

/** useTaskChanges sends changes, and asks where somebody else was faster or works on the ticket. */
export function useTaskChanges(board: string | undefined, onChanged: () => Promise<unknown>) {
  const [asking, setAsking] = useState<Asking | null>(null)
  const changed = useRef(onChanged)
  changed.current = onChanged

  const askActive = useCallback(
    (keys: string[]) =>
      new Promise<boolean>((resolve) =>
        setAsking({
          kind: 'active', keys,
          answer: (goOn) => {
            setAsking(null)
            resolve(goOn)
          },
        }),
      ),
    [],
  )

  /** Changes one ticket. The promise settles when the page shows how it is now. */
  const save = useCallback(
    async (first: TaskChange): Promise<Saved> => {
      let change = first
      let confirmed: string[] = []
      try {
        for (;;) {
          const [outcome] = await changeTasks(board!, [change], confirmed)
          if (outcome.done) {
            await changed.current()
            return { done: true }
          }
          if (outcome.confirm) {
            if (!(await askActive([outcome.key]))) return { done: false, kept: true }
            confirmed = [outcome.key]
            continue
          }
          if (!outcome.conflict) {
            if (outcome.unsure) await changed.current()
            return { done: false, error: wordsOf(outcome) }
          }
          const conflict = outcome.conflict
          const writeMine = await new Promise<boolean>((resolve) =>
            setAsking({
              kind: 'conflict', key: outcome.key, conflict,
              answer: (mine) => {
                setAsking(null)
                resolve(mine)
              },
            }),
          )
          if (!writeMine) {
            await changed.current()
            return { done: false, kept: true }
          }
          change = { ...change, from: conflict.seen }
        }
      } catch (failure) {
        // The connection to the daemon can break after it began: then nobody knows either.
        const refused = failure instanceof APIError && !failure.body.unsure
        if (!refused) await changed.current()
        return { done: false, error: refused ? errorMessage(failure) : `${errorMessage(failure)} ${UNSURE}` }
      }
    },
    [board, askActive],
  )

  /** Changes many. Those that somebody works on are asked about once, all together. */
  const saveMany = useCallback(
    async (changes: TaskChange[], together: boolean): Promise<TaskOutcome[]> => {
      try {
        const first = await changeTasks(board!, changes)
        const active = first.filter((outcome) => outcome.confirm).map((outcome) => outcome.key)
        if (active.length === 0 || !(await askActive(active))) return first
        // All or none: then none has happened yet, and all are sent again.
        const again = together ? changes : changes.filter((change) => active.includes(change.key))
        const second = await changeTasks(board!, again, active)
        return first.map((outcome) => second.find((next) => next.key === outcome.key) ?? outcome)
      } finally {
        await changed.current()
      }
    },
    [board, askActive],
  )

  return { asking, save, saveMany }
}

export type SaveTask = ReturnType<typeof useTaskChanges>['save']
