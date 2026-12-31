import type { Snapshot, Wait } from '@/api/types'
import { useAway } from '@/hooks/useAway'
import { plural } from '@/lib/plural'
import { viewOf, waitFor } from '@/lib/sessionState'
import { HomeClock } from './HomeClock'

export function OverviewWelcome({ snapshot, questions, finished, recover, unavailable, isNew, clock }: {
  snapshot: Snapshot | null
  questions: Wait[]
  finished: Wait[]
  recover: number
  unavailable: boolean
  isNew: boolean
  clock: boolean
}) {
  const isAway = useAway()
  const views = snapshot?.sessions.map((session) => viewOf(session, waitFor(snapshot, session.id), isAway(session.id))) ?? []
  const count = (view: (typeof views)[number]) => views.filter((value) => value === view).length
  const running = count('running')
  const away = count('away')
  const open = views.length - count('ended') - away
  const summary = [
    running && `${running} running`,
    finished.length && plural(finished.length, 'finished turn'),
    recover && `${recover} to recover`,
    away && `${away} out of reach`,
  ].filter(Boolean).join(' · ')
  const fallback = open ? `${open} open` : questions.length ? plural(questions.length, 'request') + ' waiting' : unavailable ? 'Some sessions are unavailable.' : 'No sessions are open.'
  return (
    <div className="overview-welcome relative isolate grid min-w-0 items-center gap-3.5 overflow-hidden rounded-[1.125rem] border border-primary/20 bg-[radial-gradient(ellipse_at_top_right,hsl(var(--primary)/0.19),transparent_78%)] bg-card px-4 py-4 before:pointer-events-none before:absolute before:-z-10 before:-right-24 before:-top-44 before:h-80 before:w-[28rem] before:-rotate-[25deg] before:rounded-[50%] before:border before:border-primary/15 after:pointer-events-none after:absolute after:-z-10 after:-right-36 after:-top-52 after:h-96 after:w-[33rem] after:-rotate-[25deg] after:rounded-[50%] after:border after:border-primary/15 @[40rem]:min-h-[10.625rem] @[40rem]:grid-cols-[minmax(0,1fr)_auto] @[40rem]:gap-5 @[40rem]:px-8 @[40rem]:py-6">
      <div className="min-w-0">
        <h1 className="sr-only">Overview</h1>
        <p className="overview-welcome-title text-[2.125rem] font-semibold leading-[1.04] tracking-[-0.06em] @[40rem]:text-[clamp(2.5rem,5cqw,3.5rem)]">{isNew ? 'Welcome to SessionBay.' : 'Welcome back.'}</p>
        {snapshot && <p className="mt-1.5 text-[13px] text-muted-foreground @[40rem]:mt-3 @[40rem]:text-sm">{isNew ? 'No sessions yet.' : summary || fallback}</p>}
      </div>
      {clock && <HomeClock />}
    </div>
  )
}
