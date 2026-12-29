import { useMemo, useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { AlertCircle } from 'lucide-react'
import type { Snapshot } from '@/api/types'
import { ActivityFeed } from '@/components/ActivityFeed'
import { LiveGroups, waitingIn } from '@/components/GroupList'
import { HomeClock } from '@/components/home/HomeClock'
import { HomeClosePlain } from '@/components/home/HomeClosePlain'
import { ServerFilter } from '@/components/home/ServerFilter'
import { ProjectList } from '@/components/home/ProjectList'
import { PullsLine } from '@/components/home/PullsLine'
import { Welcome } from '@/components/home/Welcome'
import { YardGlance } from '@/components/home/YardGlance'
import { LaunchDialog } from '@/components/LaunchDialog'
import { LiveEmpty } from '@/components/LiveEmpty'
import { NeedsYouZone } from '@/components/NeedsYouZone'
import { PastRow } from '@/components/PastRow'
import { RecoveryList } from '@/components/RecoveryList'
import { ProgressPanel } from '@/components/ProgressPanel'
import { Section } from '@/components/Section'
import { SessionList } from '@/components/simple/SessionList'
import { useSessionDialogs } from '@/components/SessionDialogs'
import { Button } from '@/components/ui/button'
import { YardSummary } from '@/components/YardSummary'
import { useListPlace } from '@/hooks/useListPlace'
import { knownWaits, useAway } from '@/hooks/useAway'
import { useHome } from '@/hooks/useHome'
import { useRecent } from '@/hooks/useRecent'
import { usePageTitle } from '@/hooks/usePageTitle'
import { startersOf, useAgents, useQuickStart } from '@/hooks/useQuickStart'
import { plural } from '@/lib/plural'
import type { ServerStatus } from '@/api/servers'
import { onlyServer } from '@/lib/serverRef'
import { sessionLabel } from '@/lib/sessionName'
import { isQuestion, waitFor } from '@/lib/sessionState'
import { cn } from '@/lib/utils'
import { useLayout } from '@/lib/view'
import { useShell } from '../shellContext'

/** How much of the activity stands there before the user asks for all. */
const ACTIVITY_SHOWN = 10

const NO_SERVERS: ServerStatus[] = []

/** The home page: what needs the user, what the sessions report, what else runs, what ended lately, where to start something, and
 *  what happened meanwhile. Beside the sidebar of the simple view it goes without what runs, and on a
 *  phone the list of that view takes its place, with the rest only while nothing runs. */
export function HomePage() {
  const { snapshot: all, servers = [], healthz, toast, error } = useShell()
  const navigate = useNavigate()
  const { server: asked } = useSearch({ strict: false })
  const layout = useLayout()
  // A server that is no longer there hides nothing. The list of the simple view has a filter of its own.
  const only = layout === 'full' && asked !== undefined && servers.length > 0 && (asked === '' || servers.some((s) => s.key === asked)) ? asked : null
  const isAway = useAway()
  const snapshot = useMemo(() => all && knownWaits(only !== null ? onlyServer(all, only) : all, isAway), [all, only, isAway])
  // Projects, activity and what to recover are only of this server.
  const ownShown = only === null || only === ''
  // The server that the dialog starts with, '' for this one.
  const [launchOn, setLaunchOn] = useState<string | null>(null)
  const launch = () => setLaunchOn('')
  const [allActivity, setAllActivity] = useState(false)
  // Bumped after an action of this page: a deleted ended session changes no snapshot.
  const [changes, setChanges] = useState(0)
  const changed = () => setChanges((n) => n + 1)
  const { actionsOf, dialog } = useSessionDialogs(toast, changed, servers)
  const { data: home, error: homeError } = useHome(all, changes)
  const agents = useAgents()
  const starters = startersOf(agents)
  const quick = useQuickStart()
  const waits = snapshot?.needs_you.filter((wait) => !wait.ledger_id || waitFor(snapshot, wait.ledger_id) === wait) ?? []
  const waitActions = layout === 'full' && snapshot ? { snapshot, actionsOf } : undefined
  const isList = layout === 'list'
  useListPlace(isList)
  const title = layout === 'sidebar' ? 'Overview' : 'Sessions'
  const questions = waits.filter(isQuestion)
  usePageTitle(questions.length > 0 ? `(${questions.length}) ${title}` : title)

  const live = snapshot?.sessions.length ?? 0
  // Those that wait have their cards at the top, and nothing shows them again.
  const waiting = waitingIn(snapshot)
  const others = snapshot?.sessions.filter((s) => !waiting.has(s.id)) ?? []
  const ended = others.filter((s) => s.agent_exited).length
  const running = others.length - ended
  const isNew = home?.sessions === 0 && all?.sessions.length === 0 && servers.length === 0
  const unreadable = snapshot?.unparseable_count ?? 0
  const activity = home?.activity ?? []

  const isBrief = isList && live > 0
  const recent = useRecent(home?.recent, isBrief ? NO_SERVERS : servers, only, all, changes) // not shown when brief
  // Without what runs, there may be nothing for the wide column. Then the others share its place.
  const hasWork = (layout === 'full' && others.length > 0) || live === 0 || Boolean(snapshot?.recovery_count || snapshot?.progress.length || recent.length)
  const recovery = ownShown && snapshot && snapshot.recovery_count > 0 && (
    <Section title="To recover" aside={<span className="tabular-nums">{plural(snapshot.recovery_count, 'session')}</span>}>
      <RecoveryList stamp={`${snapshot.recovery_count} ${changes}`} onChanged={changed} />
    </Section>
  )

  return (
    <div className="space-y-6" data-plain={isList || undefined}>
      <h1 className="sr-only">{title}</h1>
      <HomeClosePlain />
      {isList && <SessionList isPhone onNew={(server = '') => setLaunchOn(server)} />}
      {/* Not before the daemon says whether it is wanted, so that a hidden one never flashes. */}
      {!isList && healthz && healthz.clock !== false && <HomeClock />}
      {!isList && (
        <>
          <YardSummary snapshot={snapshot} />
          {layout === 'full' && <ServerFilter only={only} onOnly={(server) => void navigate({ to: '.', search: server === null ? {} : { server }, replace: true })} />}
          <NeedsYouZone waits={questions} instead={waitActions} />
          <NeedsYouZone kind="finished" waits={waits.filter((wait) => !isQuestion(wait))} instead={waitActions} />
          {ownShown && <PullsLine counts={snapshot?.pulls} />}
        </>
      )}
      {isList && <PullsLine counts={snapshot?.pulls} />}

      {error && !snapshot && <Problem text={error} />}
      {homeError && !home && <Problem text={homeError} />}
      {!snapshot && !error && !isList && <p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Loading…</p>}

      {isNew && <Welcome healthz={healthz} agents={agents} projects={home.projects} starters={starters} quick={quick} onLaunch={launch} />}

      {snapshot && isBrief && (
        <>
          {recovery}
          <Reports snapshot={snapshot} />
          <p className="text-center text-sm text-muted-foreground">
            <HistoryLink />
          </p>
        </>
      )}

      {snapshot && !isNew && !isBrief && (
        <div className={cn('grid items-start gap-x-6 gap-y-7', hasWork && (layout !== 'sidebar' ? 'xl:grid-cols-[minmax(0,1fr)_22rem]' : 'min-[87.5rem]:grid-cols-[minmax(0,1fr)_22rem]'))}>
          <div className="min-w-0 space-y-7 empty:hidden">
            {layout === 'full' && <Reports snapshot={snapshot} apart />}
            {(live === 0 || (layout === 'full' && others.length > 0)) && (
              <Section title="Live" aside={live > 0 && <span className="tabular-nums">{[running > 0 && plural(running, others.length < live ? 'other session' : 'session'), ended > 0 && `${ended} ended`].filter(Boolean).join(', ')}</span>}>
                {live === 0 ? <LiveEmpty healthz={healthz} onLaunch={launch} /> : <LiveGroups snapshot={snapshot} actionsOf={actionsOf} />}
              </Section>
            )}
            {layout !== 'full' && <Reports snapshot={snapshot} />}

            {recovery}

            {recent.length > 0 && (
              <Section title="Recent work" aside={<HistoryLink />}>
                <ul className="glass divide-y divide-border rounded-[1.375rem]">
                  {recent.map((session) => (
                    <PastRow key={session.id} session={session} {...actionsOf(session)} onResume={() => void quick.resume(session)} />
                  ))}
                </ul>
              </Section>
            )}
          </div>

          {ownShown && home && (
            <div className={cn('grid min-w-0 items-start gap-x-6 gap-y-7 md:grid-cols-2', hasWork && (layout !== 'sidebar' ? 'xl:grid-cols-1' : 'min-[87.5rem]:grid-cols-1'))}>
              <Section title="At a glance">
                <YardGlance home={home} />
              </Section>
              {home.projects.length > 0 && (
                <Section title="Projects" className={cn('md:row-span-2', hasWork && (layout !== 'sidebar' ? 'xl:row-span-1' : 'min-[87.5rem]:row-span-1'))}>
                  <ProjectList projects={home.projects} starters={starters} quick={quick} />
                </Section>
              )}
              {activity.length > 0 && (
                <Section title="Activity">
                  <div className="glass rounded-[1.375rem] p-2">
                    <ActivityFeed items={allActivity ? activity : activity.slice(0, ACTIVITY_SHOWN)} />
                    {activity.length > ACTIVITY_SHOWN && (
                      <Button size="sm" variant="ghost" className="mt-1 w-full text-xs text-muted-foreground" aria-expanded={allActivity} onClick={() => setAllActivity(!allActivity)}>
                        {allActivity ? 'Show less' : `Show ${activity.length - ACTIVITY_SHOWN} more`}
                      </Button>
                    )}
                  </div>
                </Section>
              )}
            </div>
          )}
        </div>
      )}

      {unreadable > 0 && (
        <p className="px-1.5 text-sm text-muted-foreground">
          {plural(unreadable, 'record')} of your agents could not be read, so a session may wait without a sign here. Run{' '}
          <code className="font-mono text-foreground">helmyard doctor</code> on the machine that runs Helmyard.
        </p>
      )}

      {dialog}
      {launchOn !== null && <LaunchDialog server={launchOn} onClose={() => setLaunchOn(null)} />}
    </div>
  )
}

/** What the sessions report of their work. In the full view, which has room for two side by side, each
 *  leads to its session. */
function Reports({ snapshot: { progress, sessions, groups }, apart }: { snapshot: Snapshot; apart?: boolean }) {
  if (progress.length === 0) return null
  return (
    <Section title="Progress">
      <div className={apart ? cn('grid items-start gap-3', progress.length > 1 && 'md:grid-cols-2') : 'space-y-3'}>
        {progress.map((report) => {
          const session = sessions.find((s) => s.id === report.session)
          return (
            <ProgressPanel
              key={`${report.group_key} ${report.session ?? ''}`}
              progress={report}
              from={session ? sessionLabel(session) : groups.find((group) => group.key === report.group_key)?.title}
              ended={Boolean(report.session) && !session}
              apart={apart}
            />
          )
        })}
      </div>
    </Section>
  )
}

function HistoryLink() {
  return (
    <Link to="/history" className="inline-flex min-tap-44 items-center justify-end underline-offset-2 hover:text-foreground hover:underline">
      All sessions
    </Link>
  )
}

function Problem({ text }: { text: string }) {
  return (
    <p role="alert" className="flex items-center gap-2 text-sm text-destructive-text">
      <AlertCircle aria-hidden="true" className="h-4 w-4 shrink-0" />
      {text}
    </p>
  )
}
