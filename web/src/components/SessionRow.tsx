import { useOpens } from '@/hooks/useOpens'
import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { SquareTerminal } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { SessionMenu, SessionMenuItems, type SessionActionHandlers } from '@/components/SessionActions'
import { ServerLabel } from '@/components/ServerLabel'
import { DEEPEST_INDENT, DepthMark, levelWords } from '@/components/DepthMark'
import { SessionBadge } from '@/components/SessionBadge'
import { StateDot } from '@/components/StateDot'
import { TemporaryBadge } from '@/components/TemporaryBadge'
import { usePointMenu } from '@/components/workspace/OpenIn'
import type { LatestOutput, LiveSession, Session } from '@/api/types'
import { useAway } from '@/hooks/useAway'
import { folderName } from '@/lib/folderName'
import { pauseText } from '@/lib/pause'
import { formatElapsed, formatRelative } from '@/lib/relativeTime'
import { isShell, kindOf } from '@/lib/sessionKind'
import { sessionLabel } from '@/lib/sessionName'
import { LOOKS, type SessionView } from '@/lib/sessionState'
import { cn } from '@/lib/utils'
import { waitingCount } from '@/lib/waitingCount'
import { VERBS } from '@/lib/verbs'

interface SessionRowProps extends SessionActionHandlers {
  session: Session | LiveSession
  /** How it stands. */
  view: SessionView
  /** The session it helps, where that one does not stand above it. */
  helperOf?: string
  /** How far it hangs under the pane of the session it helps, 0 where it stands by itself. */
  indent?: number
  /** How deep it is among those that started each other, and the names down to it. */
  depth?: number
  path?: string[]
  /** The one that started it, where known. */
  by?: string
}

/** What the agent did or said last. It is only ever text. */
function Latest({ latest }: { latest: LatestOutput }) {
  return (
    <p data-latest className="mt-1.5 line-clamp-2 break-words font-mono text-[13px] leading-normal text-muted-foreground">
      {latest.verb && <span className="text-foreground">{VERBS[latest.verb]} </span>}
      {latest.text}
    </p>
  )
}

interface SessionFactsProps {
  session: Session | LiveSession
  helperOf?: string
  /** What else tells it apart, at the end of the line. */
  children?: ReactNode
}

/** The small line that tells a session apart: where it is, what it is and whom it helps. */
export function SessionFacts({ session, helperOf, children }: SessionFactsProps) {
  const { mail } = session as Partial<LiveSession>
  return (
    <div className="mt-1.5 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
      <ServerLabel of={session.id} />
      {helperOf && <span>helper of {helperOf}</span>}
      <span>{kindOf(session)}</span>
      {/* Above the link that covers the pane, so that its title shows. */}
      <TemporaryBadge session={session} className="relative z-[1]" />
      <span className="min-w-0 truncate" title={session.cwd}>
        {folderName(session.cwd)}
      </span>
      {mail && mail.length > 0 && <span>{waitingCount(mail.length)}</span>}
      {session.state === 'dead' && <span>ended {formatRelative(session.updated_at)}</span>}
      {children}
    </div>
  )
}

/** SessionRow is the pane of one session in a list: its name and state, its latest output, what tells
 *  it apart, and what can be done with it. All of the pane opens the session. */
export function SessionRow({ session, view: stands, helperOf, indent = 0, depth = 0, path = [], by, ...actions }: SessionRowProps) {
  const name = sessionLabel(session)
  const isAway = useAway()(session.id)
  const view = isAway ? 'away' : stands
  const { last_activity: active, latest, paused: limit } = session as Partial<LiveSession>
  const paused = isAway ? undefined : limit
  const opens = useOpens()
  const point = usePointMenu((returnFocus) => <SessionMenuItems session={session} returnFocus={returnFocus} {...actions} />)
  return (
    <div
      data-session={session.id}
      onContextMenu={session.state === 'stopping' ? undefined : point.onContextMenu}
      className={cn('relative px-4 pb-3.5 pt-2', view === 'needs_you' ? 'glass-amber' : 'glass', indent ? cn('mr-3 rounded-b-[1.25rem]', indent === 1 ? 'ml-8' : 'ml-14') : 'rounded-[1.375rem]')}
    >
      <div className="flex min-h-9 items-center gap-2.5">
        <StateDot tone={LOOKS[view].tone} label={view === 'ended' && session.agent_exited ? 'agent ended' : LOOKS[view].label} />
        {isShell(session) && <SquareTerminal aria-hidden="true" data-shell className="-mr-1 h-4 w-4 shrink-0 text-muted-foreground" />}
        <Link
          to="/sessions/$sessionId"
          {...opens(false)}
          params={{ sessionId: session.id }}
          className={cn(
            'flex min-w-0 items-center gap-1.5 font-semibold tracking-[-0.01em] outline-none after:absolute after:inset-0 after:rounded-[1.375rem] hover:after:bg-foreground/[0.03] focus-visible:after:ring-2 focus-visible:after:ring-ring',
            indent ? 'text-[15px]' : 'text-[17px]',
          )}
          aria-label={depth > DEEPEST_INDENT ? `Open session ${name}, ${levelWords(depth, by)}` : `Open session ${name}`}
        >
          {/* Above what covers the pane, so that its title shows. */}
          <DepthMark depth={depth} path={path} by={by} className="relative z-[1]" />
          <span className="truncate">{name}</span>
        </Link>
        <span className="ml-auto flex shrink-0 items-center gap-1.5">
          {!isAway && (session.state === 'pending' || session.state === 'stopping') && <Badge variant={LOOKS[session.state === 'pending' ? 'starting' : 'stopping'].badge}>{session.state}</Badge>}
          {!isAway && <SessionBadge view={view} agentExited={session.agent_exited} exitCode={session.exit_code} />}
          {active && (
            <span className="text-[13px] tabular-nums text-muted-foreground" title={`active ${formatRelative(active)}`}>
              <span className="sr-only">active </span>
              {formatElapsed(active)}
              <span className="sr-only"> ago</span>
            </span>
          )}
          <SessionMenu session={session} name={name} {...actions} />
        </span>
      </div>
      {paused && <p data-paused className="mt-1 break-words text-[15px]">{pauseText(paused)}</p>}
      {latest && <Latest latest={latest} />}
      <SessionFacts session={session} helperOf={helperOf}>
        {session.ticket_key && !name.includes(session.ticket_key) && <span className="font-mono">{session.ticket_key}</span>}
      </SessionFacts>
      {point.menu}
    </div>
  )
}
