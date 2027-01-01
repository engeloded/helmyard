import { useAway } from '@/hooks/useAway'
import { Link } from '@tanstack/react-router'
import { SquareTerminal } from 'lucide-react'
import { Marked } from '@/components/Marked'
import { SessionMenu, SessionMenuItems, type SessionActionHandlers } from '@/components/SessionActions'
import { ServerLabel } from '@/components/ServerLabel'
import { StateDot } from '@/components/StateDot'
import { TemporaryBadge } from '@/components/TemporaryBadge'
import { usePointMenu } from '@/components/workspace/OpenIn'
import type { PastSession } from '@/api/types'
import { folderName } from '@/lib/folderName'
import { endedBadly, endWords } from '@/lib/happenings'
import { formatRelative, formatTime } from '@/lib/relativeTime'
import { isShell, kindOf } from '@/lib/sessionKind'
import { sessionLabel } from '@/lib/sessionName'
import { LOOKS, type SessionView } from '@/lib/sessionState'
import { cn } from '@/lib/utils'

interface PastRowProps extends SessionActionHandlers {
  session: PastSession
  /** How it stands, for one that the live list has. */
  view?: SessionView
  /** What was searched for. */
  query?: string
}

/** PastRow is one session of the history: how it ended, what its agent said last, and the way back
 *  into it. All of the row opens the session. */
export function PastRow({ session, view, query, ...actions }: PastRowProps) {
  const name = sessionLabel(session)
  const { end, last_message: said } = session
  const over = session.state === 'dead'
  const isUnknown = useAway()(session.id) && !over
  const at = over ? (end?.at ?? session.updated_at) : session.created_at
  const point = usePointMenu((returnFocus) => <SessionMenuItems session={session} returnFocus={returnFocus} {...actions} />)
  return (
    <li data-session={session.id} onContextMenu={session.state === 'stopping' ? undefined : point.onContextMenu} className="relative px-4 py-3 first:rounded-t-[1.375rem] last:rounded-b-[1.375rem]">
      <div className="flex min-h-8 items-center gap-2.5">
        <StateDot {...LOOKS[isUnknown ? 'away' : view ?? (over ? 'ended' : 'open')]} />
        {isShell(session) && <SquareTerminal aria-hidden="true" data-shell className="-mr-1 h-4 w-4 shrink-0 text-muted-foreground" />}
        <Link
          to="/sessions/$sessionId"
          params={{ sessionId: session.id }}
          className="min-w-0 truncate font-semibold tracking-[-0.01em] outline-none after:absolute after:inset-0 after:rounded-[1.25rem] hover:after:bg-foreground/[0.03] focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring"
          aria-label={`Open session ${name}`}
        >
          <Marked text={name} query={query} />
        </Link>
        <span className="ml-auto shrink-0">
          <SessionMenu session={session} name={name} {...actions} />
        </span>
      </div>
      {said && (
        <p data-said className="mt-0.5 line-clamp-2 break-words text-sm text-muted-foreground">
          {said}
        </p>
      )}
      <div className="mt-1 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
        <span title={formatTime(at)}>
          {over && end && <span className={cn(endedBadly(end) && 'text-destructive-text')}>{endWords(end)} </span>}
          {over ? !end && 'Ended ' : 'Started '}
          {formatRelative(at)}
        </span>
        <ServerLabel of={session.id} />
        <TemporaryBadge session={session} className="relative z-[1]" />
        {session.ticket_key && (
          <span>
            <Marked text={session.ticket_key} query={query} />
          </span>
        )}
        <span>
          <Marked text={isShell(session) ? kindOf(session) : [session.agent, session.model].filter(Boolean).join(', ')} query={query} />
        </span>
        <span className="min-w-0 truncate" title={session.cwd}>
          <Marked text={query ? session.cwd : folderName(session.cwd)} query={query} />
        </span>
      </div>
      {point.menu}
    </li>
  )
}
