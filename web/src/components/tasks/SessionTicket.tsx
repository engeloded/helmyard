import { useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { ExternalLink } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { linkSession } from '@/api/tasks'
import type { About, Session } from '@/api/types'
import { useTaskChanges } from '@/hooks/useTaskChanges'
import { useTask, useTaskBoards } from '@/hooks/useTasks'
import { errorMessage } from '@/lib/errorMessage'
import { sessionLabel } from '@/lib/sessionName'
import { LineStore } from '@/lib/tasks/lines'
import { LinkTicketDialog } from './LinkTicketDialog'
import { OfProject } from './OfProject'
import { FieldEdit } from './TaskFields'
import { TaskQuestions } from './TaskQuestions'

interface Props {
  session: Session
  ticket?: About['ticket']
  /** The project with tickets that the session belongs to. */
  project?: string
  /** Changes when the tickets do. */
  stamp: string
  /** The session has another ticket now, or none. */
  onLinked: () => void
  /** Something here led to another page. */
  onLeave?: () => void
}

/** The ticket that a session works on: its title, its status to change, and the link itself. */
export function SessionTicket(props: Props) {
  /** The board in the dialog that links a ticket, while that is open. */
  const [linking, setLinking] = useState<string>()
  return (
    <OfProject name={props.project} board={linking ?? props.ticket?.board}>
      <Linked {...props} linking={linking} onLinking={setLinking} />
    </OfProject>
  )
}

function Linked({ linking, onLinking, session, ticket, project, stamp, onLinked, onLeave }: Props & { linking?: string; onLinking: (board?: string) => void }) {
  const { told } = useTaskBoards(project, stamp)
  const board = told?.boards.find((one) => one.project === ticket?.project && one.id === ticket.board)
  const at = ticket?.project && ticket.board ? { project: ticket.project, id: ticket.board } : undefined
  const { task, error, reread } = useTask(at, ticket?.key, stamp)
  const { asking, save } = useTaskChanges(board, reread)
  const [lines] = useState(() => new LineStore())
  // The dialog ends with the rest.
  useEffect(() => () => onLinking(undefined), [onLinking])
  const [failure, setFailure] = useState('')
  const unlink = async () => {
    setFailure('')
    try {
      await linkSession(session.id, null)
      onLinked()
    } catch (problem) {
      setFailure(errorMessage(problem))
    }
  }
  const usable = (told?.boards ?? []).filter((one) => !one.problem)
  const status = board?.fields.find(({ id }) => id === 'status')
  const title = task?.title || ticket?.title
  const url = task?.url ?? ticket?.url
  return (
    <div className="space-y-2.5 px-2 text-[13px]">
      {ticket ? (
        <>
          <div className="flex min-w-0 items-start gap-2">
            <div className="min-w-0 flex-1">
              {ticket.board ? (
                <Link to="/tasks" search={{ project: ticket.project, board: ticket.board, ticket: ticket.key }} onClick={onLeave} className="inline-flex min-tap-44 max-w-full items-center break-words font-medium underline-offset-2 hover:underline">
                  {title || ticket.key}
                </Link>
              ) : (
                <span className="break-words font-medium">{title || ticket.key}</span>
              )}
              <p className="flex flex-wrap gap-x-2.5 text-xs text-muted-foreground">
                <span className="font-mono">{ticket.key}</span>
                {task?.priority && <span>{task.priority.name}</span>}
                {task?.epic && <span className="min-w-0 break-words">{task.epic.title || task.epic.key}</span>}
              </p>
            </div>
            {url && (
              <Tip label="Open in a new tab">
                <a href={url} target="_blank" rel="noopener noreferrer" aria-label={`Open ${ticket.key} in a new tab`} className="min-tap-44 inline-flex shrink-0 items-center justify-center p-1.5 text-muted-foreground hover:text-foreground">
                  <ExternalLink aria-hidden="true" className="h-3.5 w-3.5" />
                </a>
              </Tip>
            )}
          </div>
          {board && task && status && <FieldEdit task={task} field={status} canEdit={task.editable.includes('status')} save={save} lines={lines.of(board, task.key)} offers={[]} />}
          {ticket.board && error && !task && <p className="break-words text-xs text-muted-foreground">{error}</p>}
          <Button variant="ghost" size="sm" className="min-tap-44 -ml-2 h-8 px-2 text-xs" onClick={() => void unlink()}>
            Unlink
          </Button>
        </>
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-muted-foreground">No ticket is linked.</span>
          {usable.length > 0 && (
            <Button variant="outline" size="sm" className="min-tap-44 h-8 text-xs" onClick={() => onLinking(usable[0].id)}>
              Link a ticket
            </Button>
          )}
        </div>
      )}
      {failure && (
        <p role="alert" className="break-words text-xs text-destructive-text">
          {failure}
        </p>
      )}
      {linking !== undefined && (
        <LinkTicketDialog
          boards={usable}
          id={linking}
          onBoard={onLinking}
          name={sessionLabel(session)}
          linked={ticket?.key}
          source={told?.source.name}
          onLink={async (to) => {
            // Also after a failure: the answer can be lost after the link was made.
            await linkSession(session.id, to).finally(onLinked)
          }}
          onClose={() => onLinking(undefined)}
        />
      )}
      <TaskQuestions asking={asking} board={board} />
    </div>
  )
}
