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
  const words = (
    <div className="min-w-0">
      <h1 className="sr-only">Overview</h1>
      <p className="overview-welcome-title font-display text-[2.25rem] leading-[1.05] tracking-[-0.02em] @[40rem]:text-[clamp(2.25rem,5.4cqw,3.75rem)]">{isNew ? 'Welcome to SessionBay.' : 'Welcome back.'}</p>
      {snapshot && <p className="mt-1.5 text-[13px] text-muted-foreground @[40rem]:text-sm">{isNew ? 'No sessions yet.' : summary || fallback}</p>}
    </div>
  )
  // It stands in the sky of the scene, which stays open beside it.
  return (
    <div className="overview-welcome min-h-[12.5rem] min-w-0 pt-1">
      {clock ? <HomeClock>{words}</HomeClock> : words}
    </div>
  )
}
