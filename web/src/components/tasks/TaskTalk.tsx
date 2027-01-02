import { useRef, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ChatText } from '@/components/chat/ChatText'
import { ReadAnew } from './ElsewhereNotes'
import { commentTask } from '@/api/tasks'
import type { BoardAt, TaskBoard, TaskDetail, TaskEvent } from '@/api/tasks'
import { useTaskHistory } from '@/hooks/useTasks'
import { failureText, isRefusal } from '@/hooks/useTaskChanges'
import { formatRelative, formatTime } from '@/lib/relativeTime'
import { fieldLook } from '@/lib/tasks/look'

const quiet = 'text-sm text-muted-foreground'

const When = ({ at }: { at: string }) => (
  <time dateTime={at} title={formatTime(at)}>
    {formatRelative(at)}
  </time>
)

/** A comment being written and sent. It lives above the tabs, which drop what is in the hidden one. */
export function useComment(board: BoardAt, key: string, onSent: () => Promise<unknown>) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const sending = useRef(false)
  const send = async () => {
    if (sending.current) return
    sending.current = true
    setBusy(true)
    setError('')
    try {
      await commentTask(board, key, text)
      setText('')
      await onSent()
    } catch (failure) {
      setError(failureText(failure))
      if (!isRefusal(failure)) await onSent()
    }
    sending.current = false
    setBusy(false)
  }
  return { text, setText, busy, error, send }
}

interface TalkProps {
  board: TaskBoard
  task: TaskDetail
  comment: ReturnType<typeof useComment>
}

function Comments({ task, comment: { text, setText, busy, error, send } }: TalkProps) {
  const field = useRef<HTMLTextAreaElement>(null)
  return (
    <div className="space-y-4">
      {task.more_comments && <p className={quiet}>There are more comments than are shown here.</p>}
      {task.comments.length === 0 && <p className={quiet}>No comments.</p>}
      <ul className="space-y-4">
        {task.comments.map((one) => (
          <li key={one.id} className="space-y-1">
            <p className="text-xs text-muted-foreground">
              <span className="font-medium text-foreground">{one.author}</span> · <When at={one.at} />
            </p>
            <ChatText text={one.text} />
          </li>
        ))}
      </ul>
      {task.can_comment && (
        <form
          className="space-y-2"
          onSubmit={(event) => {
            event.preventDefault()
            if (!text.trim()) return
            // The button has nothing to send next, and the focus is not to be lost with it.
            field.current?.focus()
            void send()
          }}
        >
          <textarea ref={field} aria-label="New comment" placeholder="Write a comment" rows={3} className={fieldLook} value={text} readOnly={busy} onChange={(event) => setText(event.target.value)} />
          {error && (
            <p role="alert" className="break-words text-xs text-destructive-text">
              {error}
            </p>
          )}
          {error && <ReadAnew />}
          <div className="flex justify-end">
            <Button type="submit" size="sm" className="min-tap-44" disabled={busy || !text.trim()}>
              {busy ? 'Sending…' : 'Comment'}
            </Button>
          </div>
        </form>
      )}
    </div>
  )
}

function eventText({ what, from, to, quiet: hidden }: TaskEvent): string {
  if (hidden) return `${what} changed`
  if (from && to) return `${what}: ${from} → ${to}`
  if (to) return `${what}: ${to}`
  return from ? `${what}: ${from} removed` : what
}

function History({ board, taskKey, stamp }: { board: BoardAt; taskKey: string; stamp: string }) {
  const { history, error, again } = useTaskHistory(board, taskKey, stamp)
  if (error && !history) {
    return (
      <Alert size="compact" className="flex flex-wrap items-center gap-3">
        <span className="min-w-0 flex-1 break-words">{error}</span>
        <Button size="sm" variant="outline" className="min-tap-44" onClick={() => void again()}>
          Try again
        </Button>
      </Alert>
    )
  }
  if (!history) return <p className={quiet}>Loading…</p>
  return (
    <div className="space-y-3">
      {history.events.length === 0 && <p className={quiet}>Nothing is known of earlier changes.</p>}
      <ol className="space-y-2.5">
        {history.events.map((event, i) => (
          <li key={i} className="text-sm">
            <p className="break-words">{eventText(event)}</p>
            <p className="text-xs text-muted-foreground">
              {event.who && `${event.who} · `}
              <When at={event.at} />
            </p>
          </li>
        ))}
      </ol>
      {history.truncated && <p className={quiet}>Older changes are not shown.</p>}
      {history.since && <p className={quiet}>Kept since {formatTime(history.since)}.</p>}
    </div>
  )
}

/** The comments and the history, as far as the source has them. */
export function TaskTalk(props: TalkProps) {
  const { board, task } = props
  const { comments, history } = board.can
  if (!comments && !history) return null
  return (
    <Tabs defaultValue={comments ? 'comments' : 'history'}>
      <TabsList>
        {comments && <TabsTrigger value="comments">Comments{task.comments.length > 0 && ` ${task.comments.length}`}</TabsTrigger>}
        {history && <TabsTrigger value="history">History</TabsTrigger>}
      </TabsList>
      {comments && (
        <TabsContent value="comments">
          <Comments {...props} />
        </TabsContent>
      )}
      {history && (
        <TabsContent value="history">
          <History board={board} taskKey={task.key} stamp={JSON.stringify({ ...task, session_ids: [], actions: [] })} />
        </TabsContent>
      )}
    </Tabs>
  )
}
