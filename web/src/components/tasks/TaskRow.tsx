import { Link } from '@tanstack/react-router'
import { Circle, CircleCheck, CircleDashed, CircleDot, CircleSlash, MoreHorizontal } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { StateDot } from '@/components/StateDot'
import type { Task, TaskState, TicketAction } from '@/api/tasks'
import type { LiveSession } from '@/api/types'
import { sessionLabel } from '@/lib/sessionName'
import { cn } from '@/lib/utils'

export interface TaskContext {
  sessions: ReadonlyMap<string, LiveSession>
  waiting: ReadonlySet<string>
  onStart: (task: Task, action: TicketAction) => void
}

export interface RowContext extends TaskContext {
  /** The board's id. A link names it, since the first board can be another one tomorrow. */
  board: string
  /** The titles of the epics that the list has. */
  epics: ReadonlyMap<string, string>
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
  doing: { icon: CircleDot, look: 'text-primary' },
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
export function TaskSessions({ task, sessions, waiting, tabIndex }: { task: Task; tabIndex?: number } & Pick<TaskContext, 'sessions' | 'waiting'>) {
  return task.session_ids.map((id) => {
    const session = sessions.get(id)
    const state = waiting.has(id) ? 'needs you' : session?.agent_exited ? 'agent ended' : (session?.state ?? 'running')
    return (
      <Link
        key={id}
        to="/sessions/$sessionId"
        params={{ sessionId: id }}
        data-session={id}
        tabIndex={tabIndex}
        className="inline-flex min-w-0 max-w-full min-tap-44 items-center gap-1.5 text-xs underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <StateDot tone={waiting.has(id) ? 'waiting' : state === 'running' ? 'live' : 'quiet'} label={state} />
        <span className="min-w-0 truncate">{session ? sessionLabel(session) : 'session'}</span>
        <span className="text-muted-foreground" aria-hidden="true">
          {state}
        </span>
      </Link>
    )
  })
}

/** What a row says beside the title. Its text is only ever text. */
function Facts({ task, epics }: { task: Task } & Pick<RowContext, 'epics'>) {
  const epic = task.parent && (epics.get(task.parent) ?? task.parent)
  return (
    <>
      <span className="font-mono">{task.key}</span>
      {task.type && <span>{task.type}</span>}
      <span>{task.status}</span>
      {task.priority && <span>{task.priority.name}</span>}
      {task.blocked_by.length > 0 && (
        <Badge variant="outline" title={`Waits for ${task.blocked_by.join(', ')}`}>
          Blocked
        </Badge>
      )}
      {epic && <span className="max-w-48 truncate">{epic}</span>}
      {task.labels.map((label) => (
        <Badge key={label} variant="muted" className="max-w-40 truncate font-normal">
          {label}
        </Badge>
      ))}
      {task.people.length > 0 && <span className="max-w-48 truncate">{task.people.join(', ')}</span>}
    </>
  )
}

/** One ticket of the list. The title opens it, and with it the whole row. */
export function TaskRow({ task, as: Element = 'li', ...context }: { task: Task; as?: 'li' | 'div' } & RowContext) {
  const { board, epics, current, open, replaces, selected, canSelect, onSelect, onCurrent } = context
  const tabIndex = current === task.key ? 0 : -1
  const isSelected = selected.has(task.key)
  return (
    <Element
      data-ticket={task.key}
      className={cn('relative flex min-h-11 items-start gap-3 px-3.5 py-2.5 hover:bg-accent/40', (open === task.key || isSelected) && 'bg-accent/60')}
      onFocus={() => onCurrent(task.key)}
    >
      {canSelect && (
        <Checkbox
          checked={isSelected}
          tabIndex={tabIndex}
          aria-label={`Select ${task.key}`}
          // The area to tap is larger than the box.
          className="relative z-10 mt-0.5 before:absolute before:-inset-3.5 before:content-['']"
          onClick={(event) => onSelect(task.key, event.shiftKey)}
        />
      )}
      <StateMark state={task.state} className="mt-0.5" />
      <div className="min-w-0 flex-1">
        <Link
          to="/tasks"
          search={(last: object) => ({ ...last, board, ticket: task.key })}
          replace={replaces}
          data-row={task.key}
          tabIndex={tabIndex}
          aria-current={open === task.key || undefined}
          className={cn(
            'break-words text-[15px] font-medium leading-snug after:absolute after:inset-0 after:rounded-[inherit] after:content-[""] focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring',
            (task.state === 'done' || task.state === 'dropped') && 'text-muted-foreground',
          )}
        >
          {task.title || task.key}
        </Link>
        <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground">
          <Facts task={task} epics={epics} />
        </div>
        {task.session_ids.length > 0 && (
          <div className="relative z-10 mt-1 flex w-fit max-w-full flex-wrap gap-x-4 gap-y-1">
            <TaskSessions task={task} sessions={context.sessions} waiting={context.waiting} tabIndex={tabIndex} />
          </div>
        )}
      </div>
      <div className="relative z-10 shrink-0">
        <TaskActions task={task} onStart={context.onStart} tabIndex={tabIndex} />
      </div>
    </Element>
  )
}
