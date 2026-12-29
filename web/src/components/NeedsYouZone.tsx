import { useId } from 'react'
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

interface NeedsYouZoneProps {
  kind?: keyof typeof KINDS
  waits: Wait[]
  /** Where the page lists these sessions nowhere else, their cards also have what their rows would:
   *  what tells them apart, and what can be done with them. */
  instead?: { snapshot: Snapshot; actionsOf: ActionsOf }
}

/** What waits for the user, in the order of the server. */
export function NeedsYouZone({ waits, instead, kind = 'needs' }: NeedsYouZoneProps) {
  const { title } = KINDS[kind]
  if (waits.length === 0) return null
  return (
    <Section collapsible title={title} aside={<span className="tabular-nums">{waits.length}</span>}>
      <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
        {waits.map((wait) => (
          <WaitCard key={wait.key} wait={wait} instead={instead} kind={kind} />
        ))}
      </div>
    </Section>
  )
}

/** One wait. All of its card opens the session. One that the app did not start has no page, so its
 *  folder is shown instead. */
function WaitCard({ wait, instead, kind }: { wait: Wait; instead: NeedsYouZoneProps['instead']; kind: keyof typeof KINDS }) {
  const { view, pane, time, since } = KINDS[kind]
  const messageId = useId()
  const id = wait.outside ? undefined : wait.ledger_id
  const session = id ? instead?.snapshot.sessions.find((s) => s.id === id) : undefined
  const lead = session?.helper_of ? instead?.snapshot.sessions.find((s) => s.id === session.helper_of) : undefined
  const group = session && instead?.snapshot.groups.find((g) => g.session_ids.includes(session.id))
  const actions = session && instead?.actionsOf(session)
  const opens = useOpens()
  const point = usePointMenu((returnFocus) => session && actions && <SessionMenuItems session={session} href={sessionHref(session.id, answerView(wait).view)} returnFocus={returnFocus} {...actions} />)
  return (
    <div data-session={id} onContextMenu={session && session.state !== 'stopping' ? point.onContextMenu : undefined} className={cn(pane, 'relative min-w-0 rounded-[1.375rem] px-4', kind === 'finished' ? 'space-y-0.5 py-2' : 'space-y-1 py-3.5', id && 'hover:brightness-[1.03]')}>
      <div className="flex items-center gap-2.5" title={wait.name}>
        <StateDot {...LOOKS[view]} />
        {id ? (
          <Link
            to="/sessions/$sessionId"
            {...opens(false)}
            params={{ sessionId: id }}
            search={answerView(wait)}
            aria-label={`Open session ${wait.name}`}
            aria-describedby={messageId}
            className="min-w-0 truncate text-[17px] font-semibold tracking-[-0.01em] outline-none after:absolute after:inset-0 after:rounded-[1.375rem] focus-visible:after:ring-2 focus-visible:after:ring-ring"
          >
            {wait.name}
          </Link>
        ) : (
          <span className="min-w-0 truncate text-[17px] font-semibold tracking-[-0.01em]">{wait.name}</span>
        )}
        <span className={cn('ml-auto shrink-0 text-[13px]', time)}>
          <span className="sr-only">{since}</span>
          {formatElapsed(wait.since)}
        </span>
        {session && actions && (
          <span className="-my-1 shrink-0">
            <SessionMenu session={session} name={wait.name} {...actions} />
          </span>
        )}
      </div>
      <div id={messageId} className={cn('break-words', kind === 'finished' ? 'line-clamp-2 text-sm' : 'line-clamp-5 text-[15px]')}>{wait.message}</div>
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
      {wait.outside && <div className="break-all font-mono text-xs text-foreground">{wait.cwd}</div>}
      {point.menu}
    </div>
  )
}
