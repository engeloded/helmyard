import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { AlertCircle } from 'lucide-react'
import type { Snapshot } from '@/api/types'
import { ActivityFeed } from '@/components/ActivityFeed'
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
import { useSessionDialogs } from '@/components/SessionDialogs'
import { Button, buttonVariants } from '@/components/ui/button'
import { YardSummary } from '@/components/YardSummary'
import { useHome } from '@/hooks/useHome'
import { useRecent } from '@/hooks/useRecent'
import { useRosterSnapshot } from '@/hooks/useRosterSnapshot'
import { usePageTitle } from '@/hooks/usePageTitle'
import { startersOf, useAgents, useQuickStart } from '@/hooks/useQuickStart'
import { plural } from '@/lib/plural'
import { sessionLabel } from '@/lib/sessionName'
import { cn } from '@/lib/utils'
import { useSidebarLayout } from '@/lib/view'
import { IN_PANE } from '@/lib/workspace/pane'
import { useShell } from '../shellContext'

/** How much of the activity stands there before the user asks for all. */
const ACTIVITY_SHOWN = 10

/** The session overview: attention first, then progress, recovery and recent work. */
export function HomePage() {
  const { snapshot: all, servers = [], healthz, toast, error } = useShell()
  const hasSidebar = useSidebarLayout()
  const { snapshot, only, onOnly, questions, finished } = useRosterSnapshot()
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
  const waitActions = snapshot ? { snapshot, actionsOf } : undefined
  usePageTitle(questions.length > 0 ? `(${questions.length}) Overview` : 'Overview')

  const live = snapshot?.sessions.length ?? 0
  const isNew = home?.sessions === 0 && all?.sessions.length === 0 && servers.length === 0
  const unreadable = snapshot?.unparseable_count ?? 0
  const activity = home?.activity ?? []

  const recent = useRecent(home?.recent, servers, only, all, changes)
  const recovery = ownShown && snapshot && snapshot.recovery_count > 0 && (
    <Section collapsible title="To recover" aside={<span className="tabular-nums">{plural(snapshot.recovery_count, 'session')}</span>}>
      <RecoveryList stamp={`${snapshot.recovery_count} ${changes}`} onChanged={changed} />
    </Section>
  )
  const hasWork = live === 0 || Boolean(recovery || recent.length)

  return (
    <div className="space-y-6">
      <h1 className="sr-only">Overview</h1>
      <HomeClosePlain />
      {(servers.length > 0 || !IN_PANE) && (
        <div className="flex flex-wrap items-start justify-between gap-2">
          <ServerFilter only={only} onOnly={onOnly} />
          {!IN_PANE && (
            <Link to="/sessions" className={buttonVariants({ variant: 'outline', size: 'sm' })}>{hasSidebar ? 'Session list' : 'Live sessions'}</Link>
          )}
        </div>
      )}
      <NeedsYouZone waits={questions} instead={waitActions} />
      <NeedsYouZone kind="finished" waits={finished} instead={waitActions} />
      {snapshot && <Reports snapshot={snapshot} />}
      {ownShown && <PullsLine counts={snapshot?.pulls} />}
      {/* Not before the daemon says whether the clock is wanted. */}
      {healthz && healthz.clock !== false && <HomeClock />}
      <YardSummary snapshot={snapshot} />

      {error && !snapshot && <Problem text={error} />}
      {homeError && !home && <Problem text={homeError} />}
      {!snapshot && !error && <p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Loading…</p>}

      {isNew && <Welcome healthz={healthz} agents={agents} projects={home.projects} starters={starters} quick={quick} onLaunch={launch} />}

      {snapshot && !isNew && (
        <div className={cn('grid items-start gap-x-6 gap-y-7', hasWork && 'min-[87.5rem]:grid-cols-[minmax(0,1fr)_22rem]')}>
          <div className="min-w-0 space-y-7 empty:hidden">
            {live === 0 && (
              <Section collapsible title="Live sessions">
                <LiveEmpty healthz={healthz} onLaunch={launch} />
              </Section>
            )}

            {recovery}

            {recent.length > 0 && (
              <Section collapsible title="Recent work" aside={<HistoryLink />}>
                <ul className="glass divide-y divide-border rounded-[1.375rem]">
                  {recent.map((session) => (
                    <PastRow key={session.id} session={session} {...actionsOf(session)} onResume={() => void quick.resume(session)} />
                  ))}
                </ul>
              </Section>
            )}
          </div>

          {ownShown && home && (
            <div className={cn('grid min-w-0 items-start gap-x-6 gap-y-7 md:grid-cols-2', hasWork && 'min-[87.5rem]:grid-cols-1')}>
              <Section collapsible title="At a glance">
                <YardGlance home={home} />
              </Section>
              {home.projects.length > 0 && (
                <Section collapsible title="Projects" className={cn('md:row-span-2', hasWork && 'min-[87.5rem]:row-span-1')}>
                  <ProjectList projects={home.projects} starters={starters} quick={quick} />
                </Section>
              )}
              {activity.length > 0 && (
                <Section collapsible title="Activity">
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

/** What the sessions report of their work. Each report leads to its session. */
function Reports({ snapshot: { progress, sessions, groups } }: { snapshot: Snapshot }) {
  if (progress.length === 0) return null
  return (
    <Section collapsible title="Progress" aside={<span className="tabular-nums">{progress.length}</span>}>
      <div className={cn('grid items-start gap-3', progress.length > 1 && 'md:grid-cols-2')}>
        {progress.map((report) => {
          const session = sessions.find((s) => s.id === report.session)
          return (
            <ProgressPanel
              key={`${report.group_key} ${report.session ?? ''}`}
              progress={report}
              from={session ? sessionLabel(session) : groups.find((group) => group.key === report.group_key)?.title}
              ended={Boolean(report.session) && !session}
              apart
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
