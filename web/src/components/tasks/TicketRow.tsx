import { Link } from '@tanstack/react-router'
import { MoreHorizontal } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { StateDot } from '@/components/StateDot'
import type { LiveSession, Ticket, TicketAction, Snapshot } from '@/api/types'
import { sessionLabel } from '@/lib/sessionName'
import { isAway, LOOKS, viewOf, waitFor } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'
import { Tip } from '@/components/ui/tip'

export interface TicketContext {
  sessions: ReadonlyMap<string, LiveSession>
  /** What the sessions wait for. */
  snapshot: Snapshot | null
  onStart: (ticket: Ticket, action: TicketAction) => void
}

/** The ticket's key, which opens its page in the tracker. */
export function TicketKey({ ticket }: { ticket: Ticket }) {
  const style = 'inline-flex min-tap-44 items-center whitespace-nowrap font-mono text-xs'
  if (!ticket.url) return <span className={`${style} text-muted-foreground`}>{ticket.key}</span>
  return (
    <a href={ticket.url} target="_blank" rel="noopener noreferrer" className={`${style} underline underline-offset-2`}>
      {ticket.key}
    </a>
  )
}

/** The first action of a ticket as a button, the others in a menu. No action, no button. */
export function TicketActions({ ticket, onStart }: { ticket: Ticket } & Pick<TicketContext, 'onStart'>) {
  const [main, ...others] = ticket.actions
  if (!main) return null
  return (
    <div className="flex items-center gap-1">
      <Button size="sm" className="min-tap-44 h-8 px-3.5 text-xs" onClick={() => onStart(ticket, main)}>
        {main.label}
      </Button>
      {others.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Tip label={`More actions for ${ticket.key}`}>
              <Button size="sm" variant="ghost" className="min-tap-44 h-8 w-8 p-0" aria-label={`More actions for ${ticket.key}`}>
                <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {others.map((action) => (
              <DropdownMenuItem key={action.name} className="min-tap-44" onSelect={() => onStart(ticket, action)}>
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
export function TicketSessions({ ticket, sessions, snapshot }: { ticket: Ticket } & Pick<TicketContext, 'sessions' | 'snapshot'>) {
  const { servers } = useShell()
  return ticket.session_ids.map((id) => {
    const session = sessions.get(id)
    // The tickets name no session that has ended: one that the live list lacks is not known yet.
    const view = session ? viewOf(session, waitFor(snapshot, id), isAway(id, servers)) : 'away'
    const { tone, label } = LOOKS[view]
    const state = session?.agent_exited && view === 'ended' ? 'agent ended' : label
    return (
      <Link
        key={id}
        to="/sessions/$sessionId"
        params={{ sessionId: id }}
        data-session={id}
        className="inline-flex min-w-0 max-w-full min-tap-44 items-center gap-1.5 text-xs underline-offset-2 hover:underline"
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

/** What Jira says of a ticket, apart from its key and title. Its text is only ever text. */
export function TicketFacts({ ticket }: { ticket: Ticket }) {
  return (
    <>
      {ticket.type && <span className="text-xs text-muted-foreground">{ticket.type}</span>}
      {ticket.status && <Badge variant="secondary">{ticket.status}</Badge>}
      {ticket.missing && <span className="text-xs text-muted-foreground">not found in Jira</span>}
    </>
  )
}

export function TicketRow({ ticket, ...context }: { ticket: Ticket } & TicketContext) {
  return (
    <li data-ticket={ticket.key} className="glass rounded-[1.375rem] px-4 pb-3.5 pt-3.5">
      {ticket.title && <p className="break-words text-[17px] font-semibold leading-snug tracking-[-0.01em]">{ticket.title}</p>}
      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1">
        <TicketKey ticket={ticket} />
        <TicketFacts ticket={ticket} />
        <span className="ml-auto">
          <TicketActions ticket={ticket} onStart={context.onStart} />
        </span>
      </div>
      {ticket.session_ids.length > 0 && (
        <div className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1">
          <TicketSessions ticket={ticket} sessions={context.sessions} snapshot={context.snapshot} />
        </div>
      )}
    </li>
  )
}
