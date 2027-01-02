import { useState } from 'react'
import { X } from 'lucide-react'
import { Tip } from '@/components/ui/tip'
import { linkSession } from '@/api/tasks'
import type { BoardAt, Task, TicketAt } from '@/api/tasks'
import { errorMessage } from '@/lib/errorMessage'
import { serverOf } from '@/lib/serverRef'
import { sessionLabel } from '@/lib/sessionName'
import { fieldLook } from '@/lib/tasks/look'
import { ReadAnew } from './ElsewhereNotes'
import { TaskSessions, type TaskContext } from './TaskRow'
import { useChoice } from './useChoice'

interface Props extends Pick<TaskContext, 'sessions' | 'snapshot'> {
  board: BoardAt
  task: Task
  /** Reads the ticket again. Of two quick changes the snapshot can show only the second. */
  onLinked: () => Promise<unknown>
}

/** The sessions that work on the open ticket. One that began without it can be linked by hand. */
export function TaskSessionLinks({ board, task, sessions, snapshot, onLinked }: Props) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // The tickets are of this server, and so are the sessions that can have one. The daemon refuses a ticket
  // of a project that the session is not in.
  const free = [...sessions.values()].filter((session) => !serverOf(session.id) && session.board_project === board.project && !session.ticket_key && !session.helper_of)
  const link = async (session: string, ticket: TicketAt | null) => {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await linkSession(session, ticket)
      await onLinked()
    } catch (failure) {
      setError(errorMessage(failure))
    } finally {
      setBusy(false)
    }
  }
  const choice = useChoice<string>(busy, (session) => link(session, { project: board.project, board: board.id, key: task.key }))
  if (task.session_ids.length === 0 && free.length === 0) return null
  return (
    <section aria-label="Sessions" className="space-y-1.5">
      <h3 className="text-sm font-semibold">Sessions</h3>
      {task.session_ids.length > 0 && (
        <ul>
          {task.session_ids.map((id) => {
            const session = sessions.get(id)
            const name = session ? sessionLabel(session) : 'the session'
            return (
              <li key={id} className="flex min-w-0 items-center gap-1">
                <TaskSessions task={{ ...task, session_ids: [id] }} sessions={sessions} snapshot={snapshot} />
                <Tip label="Unlink">
                  <button
                    type="button"
                    aria-disabled={busy}
                    aria-label={`Unlink ${name}`}
                    className="min-tap-44 ml-auto inline-flex shrink-0 items-center justify-center rounded-full p-1.5 text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring aria-disabled:opacity-50"
                    onClick={() => void link(id, null)}
                  >
                    <X aria-hidden="true" className="h-3.5 w-3.5" />
                  </button>
                </Tip>
              </li>
            )
          })}
        </ul>
      )}
      {free.length > 0 && (
        <select aria-label="Link a session" className={fieldLook} value={choice.picked ?? ''} onChange={(event) => choice.choose(event.target.value || null)} {...choice.select}>
          <option value="">Link a session…</option>
          {free.map((session) => (
            <option key={session.id} value={session.id}>
              {sessionLabel(session)}
            </option>
          ))}
        </select>
      )}
      {free.length > 0 && choice.hint}
      {error && (
        <p role="alert" className="break-words text-xs text-destructive-text">
          {error}
        </p>
      )}
      {error && <ReadAnew />}
    </section>
  )
}
