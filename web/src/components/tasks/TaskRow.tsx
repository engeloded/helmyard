import { Link } from '@tanstack/react-router'
import { ArrowRight, ChevronDown, ChevronRight, Circle, CircleCheck, CircleDashed, CircleDot, CircleSlash, Lock, MoreHorizontal, Split } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { StateDot } from '@/components/StateDot'
import type { BoardAt, Task, TaskRef, TaskState, TicketAction } from '@/api/tasks'
import type { LiveSession, Snapshot } from '@/api/types'
import { useAway } from '@/hooks/useAway'
import { sessionLabel } from '@/lib/sessionName'
import { LOOKS, viewOf, waitFor } from '@/lib/sessionState'
import { foldOf, type TaskLine } from '@/lib/tasks/arrange'
import { isClosed } from '@/lib/tasks/groups'
import { isBlocked, partsOf, type Relations } from '@/lib/tasks/relations'
import { cn } from '@/lib/utils'

export interface TaskContext {
  sessions: ReadonlyMap<string, LiveSession>
  /** What the sessions wait for. */
  snapshot: Snapshot | null
  onStart: (task: Task, action: TicketAction) => void
}

export interface RowContext extends TaskContext {
  /** A link names it, since the first board can be another one tomorrow. */
  board: BoardAt
  /** The tickets of the list, and how they hang together. */
  relations: Relations
  /** The sections and the branches of the tree that are folded away. */
  folded: ReadonlySet<string>
  onFold: (id: string) => void
  /** The one row that Tab reaches; the arrows lead to the others. */
  current?: string
  open?: string
  /** Opening another ticket beside an open one is no step for Back. */
  replaces: boolean
  selected: ReadonlySet<string>
  canSelect: boolean
  onSelect: (key: string, range: boolean) => void
  onCurrent: (key: string) => void
}

const MARKS: Record<TaskState, { icon: typeof Circle; look: string }> = {
  doing: { icon: CircleDot, look: 'text-telemetry' },
  todo: { icon: Circle, look: 'text-muted-foreground' },
  later: { icon: CircleDashed, look: 'text-muted-foreground' },
  done: { icon: CircleCheck, look: 'text-success' },
  dropped: { icon: CircleSlash, look: 'text-muted-foreground' },
}

/** What the status means, in every source alike. The source's own word is its label,
 *  unless it stands beside it. */
export function StateMark({ state, status, className }: { state: TaskState; status?: string; className?: string }) {
  const { icon: Icon, look } = MARKS[state] ?? MARKS.todo
  return (
    <span title={status} className={cn('inline-flex shrink-0', className)}>
      <Icon aria-hidden="true" className={cn('h-4 w-4', look)} />
      {status && <span className="sr-only">{status}</span>}
    </span>
  )
}

/** The first action of a ticket as a button, the others in a menu. No action, no button. */
export function TaskActions({ task, onStart, tabIndex }: { task: Task; tabIndex?: number } & Pick<TaskContext, 'onStart'>) {
  const [main, ...others] = task.actions
  if (!main) return null
  return (
    <div className="flex items-center gap-1">
      <Button size="sm" variant="outline" tabIndex={tabIndex} className="min-tap-44 h-8 px-3.5 text-xs" onClick={() => onStart(task, main)}>
        {main.label}
      </Button>
      {others.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Tip label={`More actions for ${task.key}`}>
              <Button size="sm" variant="ghost" tabIndex={tabIndex} className="min-tap-44 h-8 w-8 p-0" aria-label={`More actions for ${task.key}`}>
                <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {others.map((action) => (
              <DropdownMenuItem key={action.name} className="min-tap-44" onSelect={() => onStart(task, action)}>
                {action.label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  )
}

/** The ticket's sessions, each a link with its state. */
export function TaskSessions({ task, sessions, snapshot, tabIndex }: { task: Task; tabIndex?: number } & Pick<TaskContext, 'sessions' | 'snapshot'>) {
  const isAway = useAway()
  return task.session_ids.map((id) => {
    const session = sessions.get(id)
    // The tickets name no session that has ended: one that the live list lacks is not known yet.
    const view = session ? viewOf(session, waitFor(snapshot, id), isAway(id)) : 'away'
    const { tone, label } = LOOKS[view]
    const state = session?.agent_exited && view === 'ended' ? 'agent ended' : label
    return (
      <Link
        key={id}
        to="/sessions/$sessionId"
        params={{ sessionId: id }}
        data-session={id}
        tabIndex={tabIndex}
        className="inline-flex min-w-0 max-w-full min-tap-44 items-center gap-1.5 text-xs underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <StateDot tone={tone} label={state} />
        <span className="min-w-0 truncate">{session ? sessionLabel(session) : 'session'}</span>
        <span className="text-muted-foreground" aria-hidden="true">
          {state}
        </span>
      </Link>
    )
  })
}

/** What another ticket is called in a sentence. */
export const nameOfRef = ({ key, title, entry }: TaskRef) => title || key || entry || 'another ticket'

/** How far a ticket is that holds others. Without the source's count it says only how many are listed. */
export function Progress({ task, relations }: { task: Task; relations: Relations }) {
  const listed = partsOf(relations, task.key).length
  if (!task.parts) return listed > 0 ? <span>holds {listed}</span> : null
  const { closed, total } = task.parts
  if (total === 0) return null
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden="true" className="h-1 w-12 overflow-hidden rounded-full bg-muted">
        <span className="block h-full rounded-full bg-success" style={{ width: `${Math.round((closed / total) * 100)}%` }} />
      </span>
      {closed} of {total} closed
    </span>
  )
}

/** What a row says beside the title. Its text is only ever text. */
function Facts({ line: { task, depth, after }, relations }: { line: TaskLine; relations: Relations }) {
  // In the tree the place says what holds it, unless that is not there.
  const holder = task.parent && (depth === undefined || !relations.known.has(task.parent)) && (relations.known.get(task.parent)?.title ?? task.parent)
  const waitsFor = task.blocked_by.map(nameOfRef).join(', ')
  return (
    <>
      <span className="font-mono">{task.key}</span>
      {task.type && <span>{task.type}</span>}
      <span>{task.status}</span>
      {task.priority && <span>{task.priority.name}</span>}
      {task.extra?.effort?.map((effort) => <span key={effort}>{effort}</span>)}
      {isBlocked(task) && !after && (
        <Badge variant="outline" className="gap-1" title={waitsFor ? `Waits for ${waitsFor}` : 'It waits for another ticket'}>
          <Lock aria-hidden="true" className="h-3 w-3" />
          Blocked
        </Badge>
      )}
      <Progress task={task} relations={relations} />
      {holder && <span className="max-w-48 truncate">{holder}</span>}
      {task.labels.map((label) => (
        <span key={label} className="inline-flex min-w-0 max-w-40 items-center gap-1">
          <span aria-hidden="true" className="h-1.5 w-1.5 shrink-0 rounded-full bg-muted-foreground/60" />
          <span className="truncate">{label}</span>
        </span>
      ))}
      {task.people.length > 0 && <span className="max-w-48 truncate">{task.people.join(', ')}</span>}
    </>
  )
}

/** What a ticket comes after, and how many wait for it. */
function Place({ line: { after = [], frees = 0 } }: { line: TaskLine }) {
  return (
    <div className="mt-1 space-y-0.5 text-xs text-muted-foreground">
      {after.length > 0 && (
        <p className="flex min-w-0 items-start gap-1.5">
          <ArrowRight aria-hidden="true" className="mt-0.5 h-3 w-3 shrink-0" />
          <span className="min-w-0 break-words">after {after.map(nameOfRef).join(' and ')}</span>
        </p>
      )}
      {frees > 0 && (
        <p className="flex items-center gap-1.5">
          <Split aria-hidden="true" className="h-3 w-3 shrink-0" />
          {frees === 1 ? '1 ticket waits' : `${frees} tickets wait`} for it
        </p>
      )}
    </div>
  )
}

/** So deep the tree still moves to the right. */
const DEEPEST = 6

/** One ticket of the list. The title opens it, and with it the whole row. */
export function TaskRow({ line, ...context }: { line: TaskLine } & RowContext) {
  const { task, depth, isPassed } = line
  const { board, relations, folded, onFold, current, open, replaces, selected, canSelect, onSelect, onCurrent } = context
  const tabIndex = current === task.key ? 0 : -1
  const isSelected = selected.has(task.key)
  const isFolded = folded.has(foldOf(task.key))
  const Chevron = isFolded ? ChevronRight : ChevronDown
  return (
    <li
      data-ticket={task.key}
      className={cn('relative flex min-h-11 items-start gap-3 px-3.5 py-2.5 hover:bg-accent/40', (open === task.key || isSelected) && 'bg-accent/60')}
      style={depth ? { paddingLeft: `${0.875 + Math.min(depth, DEEPEST) * 1.375}rem` } : undefined}
      onFocus={() => onCurrent(task.key)}
    >
      {canSelect && isPassed && <span className="w-4 shrink-0" />}
      {canSelect && !isPassed && (
        <Checkbox
          checked={isSelected}
          tabIndex={tabIndex}
          aria-label={`Select ${task.key}`}
          // The area to tap is larger than the box.
          className="relative z-10 mt-0.5 before:absolute before:-inset-3.5 before:content-['']"
          onClick={(event) => onSelect(task.key, event.shiftKey)}
        />
      )}
      {depth !== undefined &&
        (line.hasParts ? (
          <Tip label={isFolded ? 'Open' : 'Fold'}>
            <button
              type="button"
              tabIndex={tabIndex}
              aria-expanded={!isFolded}
              aria-label={`Tickets in ${task.key}`}
              className="relative z-10 -mx-1 mt-0.5 rounded text-muted-foreground before:absolute before:-inset-2.5 before:content-[''] hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              onClick={() => onFold(foldOf(task.key))}
            >
              <Chevron aria-hidden="true" className="h-4 w-4" />
            </button>
          </Tip>
        ) : (
          <span className="-mx-1 w-4 shrink-0" />
        ))}
      <StateMark state={task.state} className="mt-0.5" />
      <div className="min-w-0 flex-1">
        <Link
          to="/tasks"
          search={(last: object) => ({ ...last, project: board.project, board: board.id, ticket: task.key })}
          replace={replaces}
          data-row={task.key}
          tabIndex={tabIndex}
          aria-current={open === task.key || undefined}
          className={cn(
            'break-words text-[15px] font-medium leading-snug after:absolute after:inset-0 after:rounded-[inherit] after:content-[""] focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring',
            (isClosed(task.state) || isPassed) && 'text-muted-foreground',
          )}
        >
          {task.title || task.key}
        </Link>
        <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground">
          <Facts line={line} relations={relations} />
        </div>
        {line.after && <Place line={line} />}
        {task.session_ids.length > 0 && (
          <div className="relative z-10 mt-1 flex w-fit max-w-full flex-wrap gap-x-4 gap-y-1">
            <TaskSessions task={task} sessions={context.sessions} snapshot={context.snapshot} tabIndex={tabIndex} />
          </div>
        )}
      </div>
      <div className="relative z-10 shrink-0">
        <TaskActions task={task} onStart={context.onStart} tabIndex={tabIndex} />
      </div>
    </li>
  )
}
