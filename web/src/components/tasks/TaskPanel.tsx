import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useBlocker } from '@tanstack/react-router'
import { ChevronLeft, ExternalLink, X } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import type { Task, TaskBoard, TaskDetail, TaskRef } from '@/api/tasks'
import type { SaveTask } from '@/hooks/useTaskChanges'
import { offersOf } from '@/lib/tasks/fields'
import { isClosed } from '@/lib/tasks/groups'
import { cn } from '@/lib/utils'
import { FieldEdit, LineEdit, type LineDraft, type LineKeeper } from './TaskFields'
import { LoseTextDialog } from './TaskQuestions'
import { StateMark, TaskActions, TaskSessions, type TaskContext } from './TaskRow'
import { TaskTalk, useComment } from './TaskTalk'
import { TaskText, type TextDraft } from './TaskText'

/** What a key asked of the open ticket. `n` tells two alike apart. */
export interface PanelWish {
  what: 'status' | 'edit'
  n: number
}

interface Props extends TaskContext {
  board: TaskBoard
  taskKey: string
  task?: TaskDetail
  error: string | null
  /** The tickets of the list, for what can be chosen from. */
  tasks: Task[]
  /** It has the whole page, so it is left by going back. */
  alone: boolean
  wish: PanelWish | null
  /** The lines that are not saved, of all tickets. */
  lines: Map<string, LineDraft>
  save: SaveTask
  onReread: () => Promise<unknown>
  onClose: () => void
}

const BoardId = createContext('')

/** Another ticket as a link: here if it is on this board, else to its page in the source. */
function RefLink({ to }: { to: TaskRef }) {
  const board = useContext(BoardId)
  if (!to.key) return <span>{to.entry}</span>
  const look = 'inline-flex min-w-0 max-w-full min-tap-44 items-center gap-1.5 underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'
  const inside = (
    <>
      {to.state && <StateMark state={to.state} status={to.status ?? ''} />}
      <span className="shrink-0 font-mono text-xs">{to.key}</span>
      <span className="min-w-0 truncate">{to.title}</span>
    </>
  )
  if (to.away && !to.url) return <span className={look}>{inside}</span>
  if (to.away) {
    return (
      <a href={to.url} target="_blank" rel="noopener noreferrer" className={cn(look, 'hover:underline')}>
        {inside}
        <ExternalLink aria-hidden="true" className="h-3 w-3 shrink-0" />
      </a>
    )
  }
  return (
    <Link to="/tasks" search={(last: object) => ({ ...last, board, ticket: to.key })} className={cn(look, 'hover:underline')}>
      {inside}
    </Link>
  )
}

function Refs({ title, refs }: { title: string; refs: TaskRef[] }) {
  if (refs.length === 0) return null
  return (
    <section aria-label={title} className="min-w-0 space-y-1">
      <h3 className="text-sm font-semibold">{title}</h3>
      <ul className="space-y-0.5 text-sm">
        {refs.map((ref) => (
          <li key={ref.key || ref.entry} className="flex min-w-0">
            <RefLink to={ref} />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Everything about one ticket that is not in its head. */
function Body({ board, task, tasks, wish, lines: allLines, save, onReread, ...context }: Omit<Props, 'task' | 'error' | 'alone' | 'taskKey' | 'onClose'> & { task: TaskDetail }) {
  const [draft, setDraft] = useState<TextDraft | null>(null)
  const comment = useComment(board.id, task.key, onReread)
  const lines = useMemo<LineKeeper>(() => {
    const at = (field: string) => JSON.stringify([board.id, task.key, field])
    return {
      get: (field) => allLines.get(at(field)),
      set: (field, next) => void (next ? allLines.set(at(field), next) : allLines.delete(at(field))),
    }
  }, [allLines, board.id, task.key])
  const isDirty = (draft !== null && draft.text !== draft.first) || comment.text.trim() !== ''
  const leaving = useBlocker({
    shouldBlockFn: ({ current, next }) => {
      const at = (place: { pathname: string; search: object }) => JSON.stringify([place.pathname, 'ticket' in place.search && place.search.ticket, 'board' in place.search && place.search.board])
      return isDirty && next.pathname !== '/login' && at(current) !== at(next)
    },
    enableBeforeUnload: () => isDirty,
    withResolver: true,
  })

  const fields = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (wish?.what !== 'status') return
    const status = fields.current?.querySelector<HTMLSelectElement>('select[data-task-field="status"]')
    status?.focus()
    try {
      status?.showPicker?.()
    } catch {
      // Not every browser opens it for a key. It has the focus, and the arrows change it.
    }
  }, [wish])

  const title = board.fields.find((field) => field.id === 'title')
  const heading = (text: string) => (
    <h2 tabIndex={-1} data-task-title="" className="break-words text-xl font-semibold leading-snug tracking-[-0.02em] outline-none">
      {text || task.key}
    </h2>
  )
  const waitsFor = new Map(task.depends_on.map((ref) => [ref.entry ?? ref.key, ref]))
  return (
    <BoardId.Provider value={board.id}>
      <div className="space-y-5">
        <div className="space-y-2">
          {title ? (
            <LineEdit task={task} field={title} canEdit={task.editable.includes('title')} save={save} lines={lines} shown={heading} asked={wish?.what === 'edit' ? wish.n : 0} />
          ) : (
            heading(task.title)
          )}
          {task.blocked_by.length > 0 && !isClosed(task.state) && <Badge variant="outline">Blocked by {task.blocked_by.join(', ')}</Badge>}
          {(task.actions.length > 0 || task.session_ids.length > 0) && (
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
              <TaskActions task={task} onStart={context.onStart} />
              <TaskSessions task={task} sessions={context.sessions} waiting={context.waiting} />
            </div>
          )}
        </div>
        <Refs title="Replaced by" refs={task.replaced_by} />
        <div ref={fields} className="grid gap-x-4 gap-y-3 sm:grid-cols-2">
          {board.fields
            .filter((field) => field.id !== 'title' && field.kind !== 'text')
            .map((field) => (
              <FieldEdit
                key={field.id}
                task={task}
                field={field}
                canEdit={task.editable.includes(field.id)}
                save={save}
                lines={lines}
                offers={field.kind === 'tickets' ? tasks.filter((one) => one.key !== task.key).map((one) => one.key) : offersOf(board, field.id, tasks)}
                draw={field.id === 'depends_on' ? (entry) => <RefLink to={waitsFor.get(entry) ?? { key: '', entry }} /> : undefined}
              />
            ))}
        </div>
        {task.epic && <Refs title="Epic" refs={[task.epic]} />}
        <TaskText task={task} field={board.fields.find((field) => field.id === 'text')} save={save} draft={draft} onDraft={setDraft} />
        <Refs title="Tickets of this epic" refs={task.members} />
        {!board.fields.some((field) => field.id === 'depends_on') && <Refs title="Waits for" refs={task.depends_on} />}
        <Refs title="Others wait for it" refs={task.blocks} />
        <TaskTalk board={board} task={task} comment={comment} />
        {leaving.status === 'blocked' && <LoseTextDialog onLeave={leaving.proceed} onStay={leaving.reset} />}
      </div>
    </BoardId.Provider>
  )
}

/** The open ticket: beside the list, or in place of it where there is no room. */
export function TaskPanel({ task, taskKey, error, alone, onClose, ...rest }: Props) {
  const panel = useRef<HTMLElement>(null)
  useEffect(() => {
    if (alone) panel.current?.focus()
  }, [alone, taskKey])
  return (
    <section
      ref={panel}
      tabIndex={-1}
      data-task-panel=""
      aria-label={`Ticket ${taskKey}`}
      className={cn('min-w-0 outline-none', !alone && 'glass sticky top-0 max-h-[max(20rem,calc(100dvh-19.5rem))] overflow-y-auto overscroll-contain rounded-[1.375rem] px-5 pb-6 pt-3')}
    >
      <div className="mb-3 flex items-center gap-2">
        {alone && (
          <Button variant="ghost" size="sm" className="min-tap-44 -ml-2 px-2" onClick={onClose}>
            <ChevronLeft aria-hidden="true" className="mr-1 h-4 w-4" />
            Tickets
          </Button>
        )}
        {task?.url ? (
          <a href={task.url} target="_blank" rel="noopener noreferrer" className="inline-flex min-tap-44 min-w-0 items-center gap-1.5 break-all font-mono text-xs underline underline-offset-2">
            {taskKey}
            <ExternalLink aria-hidden="true" className="h-3 w-3 shrink-0" />
          </a>
        ) : (
          <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">{taskKey}</span>
        )}
        {!alone && (
          <Tip label="Close the ticket">
            <Button variant="ghost" size="sm" className="min-tap-44 ml-auto h-8 w-8 p-0" aria-label="Close the ticket" onClick={onClose}>
              <X aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        )}
      </div>
      {error && (
        <div role="alert" className="mb-3 flex flex-wrap items-center gap-3 text-sm text-destructive-text">
          <span className="min-w-0 flex-1 break-words">{error}</span>
          <Button size="sm" variant="outline" className="min-tap-44" onClick={() => void rest.onReread()}>
            Try again
          </Button>
        </div>
      )}
      {task ? <Body key={`${rest.board.id} ${task.key}`} task={task} {...rest} /> : !error && <p className="animate-pulse py-6 text-sm text-muted-foreground">Loading the ticket…</p>}
    </section>
  )
}
