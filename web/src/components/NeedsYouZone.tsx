import { useId, type ReactNode } from 'react'
import { ArrowUpRight } from 'lucide-react'
import { Link } from '@tanstack/react-router'
import { ServerLabel } from '@/components/ServerLabel'
import { Section } from '@/components/Section'
import { SessionMenu, SessionMenuItems } from '@/components/SessionActions'
import { useOpens } from '@/hooks/useOpens'
import type { ActionsOf } from '@/components/SessionDialogs'
import { SessionFacts } from '@/components/SessionRow'
import { StateDot } from '@/components/StateDot'
import { usePointMenu } from '@/components/workspace/OpenIn'
import type { Snapshot, Wait } from '@/api/types'
import { answerView } from '@/lib/answerView'
import { formatElapsed } from '@/lib/relativeTime'
import { sessionLabel } from '@/lib/sessionName'
import { LOOKS } from '@/lib/sessionState'
import { cn } from '@/lib/utils'
import { sessionHref } from '@/lib/workspace/address'

const KINDS = {
  needs: { title: 'Needs you', view: 'needs_you', pane: 'glass-amber', time: 'text-warning-foreground', since: 'waiting for ' },
  finished: { title: 'Finished', view: 'finished', pane: 'glass', time: 'text-muted-foreground', since: 'finished ' },
} as const
const RESPONSE: Record<Wait['asks'], string> = {
  plan: 'Plan to review', dialog: 'Response needed', question: 'Question', message: 'Finished',
}

interface NeedsYouZoneProps {
  kind?: keyof typeof KINDS
  waits: Wait[]
  overview?: boolean
  rosterLink?: ReactNode
  emptyText?: string
  /** Where the page lists these sessions nowhere else, their cards also have what their rows would:
   *  what tells them apart, and what can be done with them. */
  instead?: { snapshot: Snapshot; actionsOf: ActionsOf }
}

/** What waits for the user, in the order of the server. */
export function NeedsYouZone({ waits, instead, kind = 'needs', overview = false, rosterLink, emptyText }: NeedsYouZoneProps) {
  const urgent = overview && kind === 'needs'
  const title = urgent ? 'Needs you now' : KINDS[kind].title
  if (waits.length === 0 && !rosterLink) return null
  const count = urgent
    ? <span className="rounded-lg border border-[hsl(var(--warning-border)/0.6)] bg-[hsl(var(--warning-soft)/0.35)] px-2 py-0.5 text-xs tabular-nums text-warning-foreground">{waits.length}</span>
    : <span className="tabular-nums">{overview ? `${waits.length} unseen` : waits.length}</span>
  return (
    <Section collapsible={waits.length > 0} title={title} overview={overview} className={urgent ? '[&_h2]:text-[22px]' : undefined} badge={urgent && waits.length > 0 ? count : undefined} aside={rosterLink ?? count}>
      {waits.length > 0 ? (
        <div className={cn('grid grid-cols-1', urgent ? 'gap-2 @[38rem]:grid-cols-2 @[54rem]:grid-cols-3 @[38rem]:gap-3'
          : overview ? 'glass divide-y divide-border rounded-[0.875rem]' : 'gap-3 md:grid-cols-2 xl:grid-cols-3')}>
          {waits.map((wait) => (
            <WaitCard key={wait.key} wait={wait} instead={instead} kind={kind} overview={overview} />
          ))}
        </div>
      ) : emptyText && <p className="text-sm text-muted-foreground">{emptyText}</p>}
    </Section>
  )
}

/** One wait. All of its card opens the session. One that the app did not start has no page, so its
 *  folder is shown instead. */
function WaitCard({ wait, instead, kind, overview }: { wait: Wait; instead: NeedsYouZoneProps['instead']; kind: keyof typeof KINDS; overview: boolean }) {
  const { view, pane, time, since } = KINDS[kind]
  const urgent = overview && kind === 'needs'
  const messageId = useId()
  const id = wait.outside ? undefined : wait.ledger_id
  const session = id ? instead?.snapshot.sessions.find((s) => s.id === id) : undefined
  const lead = session?.helper_of ? instead?.snapshot.sessions.find((s) => s.id === session.helper_of) : undefined
  const group = session && instead?.snapshot.groups.find((g) => g.session_ids.includes(session.id))
  const actions = session && instead?.actionsOf(session)
  const opens = useOpens()
  const point = usePointMenu((returnFocus) => session && actions && <SessionMenuItems session={session} href={sessionHref(session.id, answerView(wait).view)} returnFocus={returnFocus} {...actions} />)
  const age = (
    <span className={cn('ml-auto shrink-0 text-xs tabular-nums', urgent ? 'text-muted-foreground' : time)}>
      <span className="sr-only">{since}</span>
      {formatElapsed(wait.since)}
    </span>
  )
  return (
    <div
      data-session={id}
      data-urgent-card={urgent || undefined}
      onContextMenu={session && session.state !== 'stopping' ? point.onContextMenu : undefined}
      className={cn('relative min-w-0', urgent ? 'flex flex-col gap-1 rounded-[0.875rem] border border-[hsl(var(--warning-border)/0.6)] bg-[hsl(var(--warning-soft)/0.35)] px-3 py-2.5 @[38rem]:min-h-[8.375rem] @[38rem]:px-4' :
        overview ? 'space-y-0.5 px-3.5 py-2.5' : cn(pane, 'rounded-[1.375rem] px-4', kind === 'finished' ? 'space-y-0.5 py-2' : 'space-y-1 py-3.5'), id && 'hover:brightness-[1.06]')}
    >
      {urgent && (
        <div className="flex items-center gap-2 text-xs font-semibold text-warning-foreground">
          <span aria-hidden="true"><StateDot {...LOOKS[view]} /></span>
          <span>{RESPONSE[wait.asks]}</span>
          {age}
        </div>
      )}
      <div className="flex items-center gap-2.5" title={wait.name}>
        {!urgent && <StateDot {...LOOKS[view]} />}
        {id ? (
          <Link
            to="/sessions/$sessionId"
            {...opens(false)}
            params={{ sessionId: id }}
            search={answerView(wait)}
            aria-label={`Open session ${wait.name}`}
            aria-describedby={messageId}
            className={cn('min-w-0 truncate font-semibold tracking-[-0.01em] outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring', overview ? 'text-base after:rounded-[0.875rem]' : 'text-[17px] after:rounded-[1.375rem]')}
          >
            {wait.name}
          </Link>
        ) : (
          <span className="min-w-0 truncate text-[17px] font-semibold tracking-[-0.01em]">{wait.name}</span>
        )}
        {!urgent && age}
        {session && actions && (
          <span className={cn('-my-1 shrink-0', urgent && 'ml-auto')}>
            <SessionMenu session={session} name={wait.name} {...actions} />
          </span>
        )}
      </div>
      <div id={messageId} className={cn('break-words', overview ? 'line-clamp-3 text-sm text-muted-foreground' : kind === 'finished' ? 'line-clamp-2 text-sm' : 'line-clamp-5 text-[15px]')}>{urgent ? wait.plan_preview || wait.prompt || wait.message : wait.message}</div>
      <div className={cn(urgent && 'mt-auto flex min-w-0 items-end gap-2')}>
        <div className="min-w-0 flex-1">
          {session ? (
            <SessionFacts session={session} helperOf={lead && sessionLabel(lead)}>
              {group?.url ? (
                <a href={group.url} target="_blank" rel="noreferrer" className="relative z-[1] inline-flex min-tap-44 items-center underline-offset-2 hover:text-foreground hover:underline" aria-label={`Open ticket ${group.ticket_key}`}>
                  {group.ticket_key}
                </a>
              ) : (
                group && group.kind !== 'folder' && group.kind !== 'parent_session' && <span className="min-w-0 truncate">{group.title}</span>
              )}
            </SessionFacts>
          ) : (
            <ServerLabel of={wait.key} />
          )}
          {wait.outside && <div className="break-all font-mono text-xs text-muted-foreground">{wait.cwd}</div>}
        </div>
        {urgent && id && <ArrowUpRight aria-hidden="true" className="h-4 w-4 shrink-0 text-warning-foreground" />}
      </div>
      {point.menu}
    </div>
  )
}
