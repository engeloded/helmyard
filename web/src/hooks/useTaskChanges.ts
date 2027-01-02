import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { changeTasks } from '@/api/tasks'
import type { BoardRead, TaskChange, TaskConflict, TaskOutcome } from '@/api/tasks'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** What the user has to answer before a change goes on. */
export type Asking =
  | { kind: 'conflict'; n: number; key: string; conflict: TaskConflict; answer: (what: ConflictAnswer) => void }
  | { kind: 'active'; n: number; keys: string[]; answer: (goOn: boolean) => void }

/** "later" goes back to what was typed, and decides nothing. */
export type ConflictAnswer = 'mine' | 'theirs' | 'later'

/** What became of a change of one ticket. "kept" is the user's own decision not to make it. */
export type Saved = { done: true } | { done: false; kept: true } | { done: false; kept?: false; error: string }

export const UNSURE = 'No answer came, so it may have happened or not. Look at it before you try again.'

/** The reasons that the daemon gives with an error of a source. */
const REASONS = ['not_set_up', 'login', 'forbidden', 'not_found', 'invalid', 'unsupported', 'rate_limited', 'unreachable', 'timeout', 'broken']

/** Whether the daemon itself said no. Anything else, such as a proxy that gave up, leaves open
 *  whether the change was made. */
export const isRefusal = (failure: unknown): boolean =>
  failure instanceof APIError && Boolean(failure.body.error) && !failure.body.unsure && (failure.status < 500 || REASONS.includes(failure.body.reason ?? ''))

/** Why it failed, and that nobody knows where that is so. */
export const failureText = (failure: unknown): string => (isRefusal(failure) ? errorMessage(failure) : `${errorMessage(failure)} ${UNSURE}`)

const wordsOf = (outcome: TaskOutcome): string => (outcome.unsure ? [outcome.error, UNSURE].filter(Boolean).join(' ') : (outcome.error ?? 'It was not changed.'))

/** What one outcome says to the user, "" if it is done. */
export const outcomeText = (outcome: TaskOutcome): string => {
  if (outcome.done) return ''
  // An error beside a conflict is a write that could not be confirmed: the conflict only says what is there.
  if (outcome.conflict) return outcome.error ? `${wordsOf(outcome)} There now: "${outcome.conflict.now}".` : `Somebody else changed it to "${outcome.conflict.now}".`
  if (outcome.confirm) return 'It is being worked on, so it was left as it is.'
  return wordsOf(outcome)
}

/** useTaskChanges sends changes, and asks where somebody else was faster or works on the ticket. */
export function useTaskChanges(board: BoardRead | undefined, onChanged: () => Promise<unknown>) {
  // The object is a new one with every answer of the daemon. What was begun goes on with its own board.
  const { project = '', id = '', origin = '' } = board ?? {}
  // Two fields can be saved at the same time, so there can be a question behind the first.
  const [questions, setQuestions] = useState<Asking[]>([])
  const round = useRef({
    /** Counts how often the page came to a board or left one: coming back to it is another visit. */
    visit: 0,
    /** What each open question comes to when the page goes on to another board: nothing is decided. */
    dropped: new Map<number, () => void>(),
  })
  // Before anybody can use what the page shows now: a change that was faster would count as one of the last board,
  // and its question would be dropped.
  useLayoutEffect(() => {
    const now = round.current
    now.visit++
    return () => {
      // Also when the whole page goes: a question that comes after it could never be answered.
      now.visit++
      for (const drop of [...now.dropped.values()]) drop()
    }
  }, [project, id, origin])
  const asked = useRef(0)
  const changed = useRef(onChanged)
  changed.current = onChanged

  /** Puts a question behind those that are open, and takes it away with its answer. */
  const ask = useCallback(<A,>(began: number, none: A, question: (n: number, answer: (what: A) => void) => Asking) => {
    // The answer came after the page went on: it would be asked about another board.
    if (round.current.visit !== began) return Promise.resolve(none)
    const n = ++asked.current
    return new Promise<A>((resolve) => {
      const answer = (what: A) => {
        round.current.dropped.delete(n)
        setQuestions((open) => open.filter((one) => one.n !== n))
        resolve(what)
      }
      round.current.dropped.set(n, () => answer(none))
      const next = question(n, answer)
      setQuestions((open) => [...open, next])
    })
  }, [])
  const askActive = useCallback((began: number, keys: string[]) => ask<boolean>(began, false, (n, answer) => ({ kind: 'active', n, keys, answer })), [ask])

  /** Changes one ticket. The promise settles when the page shows how it is now. */
  const save = useCallback(
    async (first: TaskChange): Promise<Saved> => {
      const began = round.current.visit
      let change = first
      let confirmed: string[] = []
      try {
        for (;;) {
          const [outcome] = await changeTasks({ project, id, origin }, [change], confirmed)
          if (outcome.done) {
            await changed.current()
            return { done: true }
          }
          if (outcome.confirm) {
            if (!(await askActive(began, [outcome.key]))) return { done: false, error: 'Not changed: it is being worked on.' }
            confirmed = [outcome.key]
            continue
          }
          if (!outcome.conflict || outcome.error) {
            if (outcome.unsure) await changed.current()
            return { done: false, error: outcomeText(outcome) }
          }
          const conflict = outcome.conflict
          const answer = await ask<ConflictAnswer>(began, 'later', (n, answer) => ({ kind: 'conflict', n, key: outcome.key, conflict, answer }))
          if (answer !== 'mine') {
            await changed.current()
            return answer === 'theirs' ? { done: false, kept: true } : { done: false, error: 'Not saved: somebody else changed it.' }
          }
          change = { ...change, from: conflict.seen }
        }
      } catch (failure) {
        // The connection to the daemon can break after it began: then nobody knows either.
        if (!isRefusal(failure)) await changed.current()
        return { done: false, error: failureText(failure) }
      }
    },
    [project, id, origin, ask, askActive],
  )

  /** Changes many. Those that somebody works on are asked about once, all together. */
  const saveMany = useCallback(
    async (changes: TaskChange[], together: boolean): Promise<TaskOutcome[]> => {
      const began = round.current.visit
      // Without an answer each of them may have happened. What an earlier answer said stays.
      const send = async (some: TaskChange[], confirmed?: string[]): Promise<TaskOutcome[]> => {
        try {
          return await (confirmed ? changeTasks({ project, id, origin }, some, confirmed) : changeTasks({ project, id, origin }, some))
        } catch (failure) {
          if (isRefusal(failure) && !confirmed) throw failure
          const unsure = !isRefusal(failure)
          return some.map(({ key }) => ({ key, done: false, unsure, error: errorMessage(failure) }))
        }
      }
      try {
        const first = await send(changes)
        const active = first.filter((outcome) => outcome.confirm).map((outcome) => outcome.key)
        if (active.length === 0 || !(await askActive(began, active))) return first
        // All or none: then none has happened yet, and all are sent again.
        const again = together ? changes : changes.filter((change) => active.includes(change.key))
        const second = await send(again, active)
        return first.map((outcome) => second.find((next) => next.key === outcome.key) ?? outcome)
      } finally {
        await changed.current()
      }
    },
    [project, id, origin, askActive],
  )

  return { asking: questions.at(0) ?? null, save, saveMany }
}

export type SaveTask = ReturnType<typeof useTaskChanges>['save']
