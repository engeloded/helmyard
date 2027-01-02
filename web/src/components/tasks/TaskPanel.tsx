import { createContext, Fragment, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Link, useBlocker, useRouterState } from '@tanstack/react-router'
import { ChevronLeft, ChevronRight, ExternalLink, Lock, MoreHorizontal, X } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import type { BoardAt, Task, TaskBoard, TaskDetail, TaskRef } from '@/api/tasks'
import type { SaveTask } from '@/hooks/useTaskChanges'
import { offersFor, refsOf } from '@/lib/tasks/fields'
import type { LineStore } from '@/lib/tasks/lines'
import { isReloading, useTyped } from '@/lib/tasks/origins'
import { isClosed } from '@/lib/tasks/groups'
import { holdersOf, isBlocked, type Relations } from '@/lib/tasks/relations'
import { cn } from '@/lib/utils'
import { useUnsaved, withinOf } from '@/lib/workspace/edits'
import { EpicOrder } from './EpicOrder'
import type { PlanWish } from './PlanDialogs'
import { FieldEdit, LineEdit, ListField } from './TaskFields'
import { LoseTextDialog } from './TaskQuestions'
import { nameOfRef, Progress, StateMark, TaskActions, type TaskContext } from './TaskRow'
import { TaskSessionLinks } from './TaskSessionLinks'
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
  relations: Relations
  /** It has the whole page, so it is left by going back. */
  alone: boolean
  wish: PanelWish | null
  /** The lines that are not saved, of all tickets. */
  lines: LineStore
  save: SaveTask
  onReread: () => Promise<unknown>
  onPlan: (wish: PlanWish) => void
  onCopyLink: () => void
  onClose: () => void
}

const OfBoard = createContext<BoardAt>({ project: '', id: '' })

/** Another ticket as a link: here if it is on this board, else to its page in the source. */
function RefLink({ to }: { to: TaskRef }) {
  const board = useContext(OfBoard)
  if (!to.key) return <span>{to.entry}</span>
  const look = 'inline-flex min-w-0 max-w-full min-tap-44 items-center gap-1.5 underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'
  // What somebody wrote beside the key.
  const note = to.entry?.startsWith(to.key) ? to.entry.slice(to.key.length).trim() : ''
  const beside = note && <span className="min-w-0 break-words text-xs text-muted-foreground">{note}</span>
  const inside = (
    <>
      {to.state && <StateMark state={to.state} status={to.status ?? ''} />}
      <span className="shrink-0 font-mono text-xs">{to.key}</span>
      <span className="min-w-0 truncate">{to.title}</span>
    </>
  )
  const link =
    to.away && !to.url ? (
      <span className={look}>{inside}</span>
    ) : to.away ? (
      <a href={to.url} target="_blank" rel="noopener noreferrer" className={cn(look, 'hover:underline')}>
        {inside}
        <ExternalLink aria-hidden="true" className="h-3 w-3 shrink-0" />
      </a>
    ) : (
      <Link to="/tasks" search={(last: object) => ({ ...last, project: board.project, board: board.id, ticket: to.key })} className={cn(look, 'hover:underline')}>
        {inside}
      </Link>
    )
  return (
    <>
      {link}
      {beside}
    </>
  )
}

function Refs({ title, refs, children, cut }: { title: string; refs: TaskRef[]; children?: ReactNode; cut?: boolean }) {
  if (refs.length === 0 && !cut) return null
  return (
    <section aria-label={title} className="min-w-0 space-y-1">
      <h3 className="text-sm font-semibold">{title}</h3>
      {children}
      <ul className="space-y-0.5 text-sm">
        {refs.map((ref) => (
          <li key={ref.key || ref.entry} className="flex min-w-0 flex-wrap items-center gap-x-2">
            <RefLink to={ref} />
          </li>
        ))}
      </ul>
      {cut && <p className="text-sm text-muted-foreground">There are more than are shown here.</p>}
    </section>
  )
}

/** What holds the ticket, from the top down. What is not in the list can be on another board, so it is no link. */
function Way({ task, relations }: { task: TaskDetail; relations: Relations }) {
  const up = holdersOf(relations, { key: task.key, parent: task.parent ?? task.epic?.key }).map((key): TaskRef => (task.epic?.key === key ? task.epic : (relations.known.get(key) ?? { key, away: true })))
  if (up.length === 0) return null
  return (
    <nav aria-label="Part of" className="flex min-w-0 flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
      {up.reverse().map((ref) => (
        <Fragment key={ref.key}>
          <RefLink to={ref} />
          <ChevronRight aria-hidden="true" className="h-3 w-3 shrink-0" />
        </Fragment>
      ))}
    </nav>
  )
}

/** A source can give the time too. The day is enough here. */
const dayOf = (at: string) => at.slice(0, 10)

/** Everything about one ticket that is not in its head. */
function Body({ board, task, tasks, relations, alone, wish, lines: allLines, save, onReread, onPlan, ...context }: Omit<Props, 'task' | 'error' | 'taskKey' | 'onClose' | 'onCopyLink'> & { task: TaskDetail }) {
  const [draft, setDraft] = useState<TextDraft | null>(null)
  const comment = useComment(board, task.key, onReread)
  const [isOrdering, setOrdering] = useState(false)
  // By the names alone: each reading brings the board as another object, and a line that is open but
  // not written in yet would be taken for one of a ticket that was left.
  const { project, id } = board
  const lines = useMemo(() => allLines.of({ project, id }, task.key), [allLines, project, id, task.key])
  const isDirty = (draft !== null && draft.text !== draft.first) || comment.text.trim() !== '' || isOrdering
  const leaving = useBlocker({
    shouldBlockFn: ({ current, next }) => {
      const at = (place: { pathname: string; search: object }) => JSON.stringify([place.pathname, 'ticket' in place.search && place.search.ticket, 'project' in place.search && place.search.project, 'board' in place.search && place.search.board])
      // UnsavedTasks asks when Tasks itself is left.
      return isDirty && next.pathname === current.pathname && at(current) !== at(next)
    },
    enableBeforeUnload: () => isDirty && !isReloading(),
    withResolver: true,
  })
  useTyped(() => [
    ...(draft !== null && draft.text !== draft.first ? [{ project, label: `${task.key}, text`, text: draft.text }] : []),
    ...(comment.text.trim() !== '' ? [{ project, label: `${task.key}, comment`, text: comment.text }] : []),
    ...(isOrdering ? [{ project, label: `${task.key}, order`, text: '' }] : []),
  ])
  useEffect(() => {
    allLines.setText(isDirty)
    return () => allLines.setText(false)
  }, [allLines, isDirty])
  useUnsaved(isDirty, useRouterState({ select: (s) => withinOf(s.location.href, ['project', 'board', 'ticket']) }))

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
  const progress = (
    <p className="text-xs text-muted-foreground">
      <Progress task={{ ...task, parts: task.parts ?? { total: task.members.length, closed: task.members.filter((one) => isClosed(one.state)).length } }} relations={relations} />
    </p>
  )
  /** How a field shows a ticket that it names. */
  const drawn = (id: string) => {
    if (id === 'parent') return (key: string) => <RefLink to={task.epic?.key === key ? task.epic : (relations.known.get(key) ?? { key, away: true })} />
    if (id !== 'depends_on' && id !== 'members') return undefined
    const refs = new Map(refsOf(task, id).map((ref) => [ref.entry ?? ref.key, ref]))
    return (entry: string) => <RefLink to={refs.get(entry) ?? { key: '', entry }} />
  }
  // What it holds has a section of its own, so it is not among the other fields.
  const members = board.fields.find((field) => field.id === 'members')
  return (
    <OfBoard.Provider value={board}>
      <div className="space-y-5">
        <div className="space-y-2">
          <Way task={task} relations={relations} />
          {title ? (
            <LineEdit task={task} field={title} canEdit={task.editable.includes('title')} save={save} lines={lines} shown={heading} asked={wish?.what === 'edit' ? wish.n : 0} />
          ) : (
            heading(task.title)
          )}
          {isBlocked(task) && (
            <Badge variant="outline" className="max-w-full gap-1 whitespace-normal">
              <Lock aria-hidden="true" className="h-3 w-3 shrink-0" />
              Blocked{task.blocked_by.length > 0 && ` by ${task.blocked_by.map(nameOfRef).join(', ')}`}
            </Badge>
          )}
          <TaskActions task={task} onStart={context.onStart} />
        </div>
        <TaskSessionLinks board={board} task={task} sessions={context.sessions} snapshot={context.snapshot} onLinked={onReread} />
        <Refs title="Replaced by" refs={task.replaced_by} />
        <div ref={fields} className="grid gap-x-4 gap-y-3 sm:grid-cols-2">
          {board.fields
            .filter((field) => field.id !== 'title' && field.id !== 'members' && field.kind !== 'text')
            .map((field) => (
              <FieldEdit
                key={field.id}
                task={task}
                field={field}
                canEdit={task.editable.includes(field.id)}
                save={save}
                lines={lines}
                offers={offersFor(board, field, tasks, task.key)}
                draw={drawn(field.id)}
              />
            ))}
        </div>
        <TaskText task={task} field={board.fields.find((field) => field.id === 'text')} save={save} draft={draft} onDraft={setDraft} />
        {board.can.order && task.is_epic && !isClosed(task.state) ? (
          <section aria-label="Tickets in it" className="min-w-0 space-y-1">
            <h3 className="text-sm font-semibold">Tickets in it</h3>
            {task.members.length > 0 && progress}
            <EpicOrder board={board} epic={task} draw={(ref) => <RefLink to={ref} />} onReread={onReread} onAdd={() => onPlan({ kind: 'fill', epic: task })} onUnsaved={setOrdering} />
          </section>
        ) : members && task.editable.includes(members.id) ? (
          <section aria-label="Tickets in it" className="min-w-0 space-y-1">
            <h3 className="text-sm font-semibold">Tickets in it</h3>
            {task.members.length > 0 && progress}
            <ListField task={task} field={members} canEdit save={save} offers={offersFor(board, members, tasks, task.key)} draw={drawn(members.id)} bare />
          </section>
        ) : (
          <Refs title="Tickets in it" refs={task.members} cut={task.more?.includes('members')}>
            {progress}
          </Refs>
        )}
        {!board.fields.some((field) => field.id === 'depends_on') && <Refs title="Waits for" refs={task.depends_on} />}
        <Refs title="Others wait for it" refs={task.blocks} cut={task.more?.includes('blocks')} />
        {(task.blocked_by.length > 0 || task.blocks.some((one) => !isClosed(one.state))) && (
          <Link
            to="/tasks"
            search={(last: object) => ({ ...last, project: board.project, board: board.id, ticket: alone ? undefined : task.key, view: 'order' as const, where: { chain: [task.key] }, filter: undefined, q: undefined })}
            className="inline-flex min-tap-44 items-center text-sm underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            Show the whole chain
          </Link>
        )}
        <Refs title="Related" refs={task.related ?? []} />
        <TaskTalk board={board} task={task} comment={comment} />
        {(task.created || task.updated) && (
          <p className="text-xs text-muted-foreground">{[task.created && `Created ${dayOf(task.created)}`, task.updated && `changed ${dayOf(task.updated)}`].filter(Boolean).join(', ')}</p>
        )}
        {leaving.status === 'blocked' && <LoseTextDialog onLeave={leaving.proceed} onStay={leaving.reset} />}
      </div>
    </OfBoard.Provider>
  )
}

/** What can be done with the whole ticket. */
function PanelMenu({ board, task, onPlan, onCopyLink }: Pick<Props, 'board' | 'onPlan' | 'onCopyLink'> & { task: TaskDetail }) {
  const { merge, split, order } = board.can
  const isOpen = !isClosed(task.state)
  const choices = [
    isOpen && split && !task.is_epic && { name: 'Split…', run: () => onPlan({ kind: 'split', task, text: task.text }) },
    isOpen && merge && { name: 'Merge with…', run: () => onPlan({ kind: 'merge', tasks: [task], isOpen: true }) },
    isOpen && order && !task.is_epic && { name: `Move to ${board.parent.toLowerCase()}…`, run: () => onPlan({ kind: 'move', tasks: [task] }) },
    { name: 'Copy the link', run: onCopyLink },
  ].filter((one) => one !== false)
  const label = `More for ${task.key}`
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label={label}>
          <Button variant="ghost" size="sm" className="min-tap-44 h-8 w-8 p-0" aria-label={label}>
            <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {choices.map(({ name, run }) => (
          <DropdownMenuItem key={name} className="min-tap-44" onSelect={run}>
            {name}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** The open ticket: beside the list, or in place of it where there is no room. */
export function TaskPanel({ task, taskKey, error, alone, onCopyLink, onClose, ...rest }: Props) {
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
        <span className="ml-auto" />
        {task && <PanelMenu board={rest.board} task={task} onPlan={rest.onPlan} onCopyLink={onCopyLink} />}
        {!alone && (
          <Tip label="Close the ticket">
            <Button variant="ghost" size="sm" className="min-tap-44 h-8 w-8 p-0" aria-label="Close the ticket" onClick={onClose}>
              <X aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        )}
      </div>
      {error && (
        <Alert size="compact" className="mb-3 flex flex-wrap items-center gap-3">
          <span className="min-w-0 flex-1 break-words">{error}</span>
          <Button size="sm" variant="outline" className="min-tap-44" onClick={() => void rest.onReread()}>
            Try again
          </Button>
        </Alert>
      )}
      {task ? <Body key={`${rest.board.project} ${rest.board.id} ${task.key}`} task={task} alone={alone} {...rest} /> : !error && <p className="py-6 text-sm text-muted-foreground">Loading the ticket…</p>}
    </section>
  )
}
