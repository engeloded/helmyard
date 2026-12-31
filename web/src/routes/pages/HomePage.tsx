import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { AlertCircle, ArrowUpRight } from 'lucide-react'
import type { Snapshot } from '@/api/types'
import { ActivityFeed } from '@/components/ActivityFeed'
import { HomeClosePlain } from '@/components/home/HomeClosePlain'
import { OverviewWelcome } from '@/components/home/OverviewWelcome'
import { ServerFilter } from '@/components/home/ServerFilter'
import { ProjectList } from '@/components/home/ProjectList'
import { PullsLine } from '@/components/home/PullsLine'
import { Welcome } from '@/components/home/Welcome'
import { YardGlance } from '@/components/home/YardGlance'
import { LaunchDialog } from '@/components/LaunchDialog'
import { InstallNudge } from '@/components/InstallNudge'
import { LiveEmpty } from '@/components/LiveEmpty'
import { NeedsYouZone } from '@/components/NeedsYouZone'
import { PastRow } from '@/components/PastRow'
import { RecoveryList } from '@/components/RecoveryList'
import { ProgressPanel } from '@/components/ProgressPanel'
import { Section } from '@/components/Section'
import { useSessionDialogs } from '@/components/SessionDialogs'
import { Button } from '@/components/ui/button'
import { useHome } from '@/hooks/useHome'
import { useRecent } from '@/hooks/useRecent'
import { useRosterSnapshot } from '@/hooks/useRosterSnapshot'
import { usePageTitle } from '@/hooks/usePageTitle'
import { startersOf, useAgents, useQuickStart } from '@/hooks/useQuickStart'
import { plural } from '@/lib/plural'
import { sessionLabel } from '@/lib/sessionName'
import { ALL_ROSTER_SERVERS } from '@/lib/sessionsSearch'
import { countWords } from '@/lib/pulls'
import { useShell } from '../shellContext'

/** How much of the activity stands there before the user asks for all. */
const ACTIVITY_SHOWN = 10

/** The session overview: welcome, attention, then the state of the work and the yard. */
export function HomePage() {
  const { snapshot: all, servers = [], healthz, toast, error, installPrompt } = useShell()
  const { snapshot, only, onOnly, questions, finished } = useRosterSnapshot()
  // Projects, activity and what to recover are only of this server.
  const ownShown = only === null || only === ''
  const unavailable = servers.some(({ key, state, listed }) => (only === null || key === only) && (state !== 'online' || listed === false))
  const waitingSummary = unavailable
    ? only === null ? 'No requests from servers that reported their sessions.' : 'Waiting status is unavailable on this server.'
    : 'Nothing needs your attention.'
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
    <Section overview collapsible title="To recover" aside={<span className="tabular-nums">{plural(snapshot.recovery_count, 'session')}</span>}>
      <RecoveryList stamp={`${snapshot.recovery_count} ${changes}`} onChanged={changed} />
    </Section>
  )
  return (
    <div data-overview className="@container mx-auto max-w-[75rem] space-y-4 sm:space-y-5">
      <OverviewWelcome
        snapshot={snapshot}
        questions={questions}
        finished={finished}
        recover={ownShown ? (snapshot?.recovery_count ?? 0) : 0}
        unavailable={unavailable}
        isNew={isNew}
        clock={!!healthz && healthz.clock !== false}
      />
      <NeedsYouZone
        overview
        waits={questions}
        instead={waitActions}
        emptyText={snapshot ? waitingSummary : undefined}
        rosterLink={<Link to="/sessions" search={{ server: only ?? ALL_ROSTER_SERVERS }} className={OVERVIEW_LINK}>Session list <ArrowUpRight aria-hidden="true" className="size-3.5" /></Link>}
      />
      <ServerFilter only={only} onOnly={onOnly} />
      {installPrompt && <InstallNudge {...installPrompt} className="mx-0" />}
      <HomeClosePlain />

      {error && !snapshot && <Problem text={error} />}
      {homeError && !home && <Problem text={homeError} />}
      {!snapshot && !error && <p role="status" className="py-8 text-center text-sm text-muted-foreground">Loading…</p>}

      {isNew && (
        <>
          <Welcome healthz={healthz} agents={agents} projects={home.projects} starters={starters} quick={quick} onLaunch={launch} />
          {snapshot && <Reports snapshot={snapshot} showPulls={ownShown} />}
        </>
      )}

      {snapshot && !isNew && (
        <div className="grid items-start gap-x-[1.375rem] gap-y-4 @[48rem]:grid-cols-[minmax(0,1.73fr)_minmax(0,1fr)]">
          <div className="min-w-0 space-y-4 empty:hidden sm:space-y-5">
            <Reports snapshot={snapshot} showPulls={ownShown} />
            <NeedsYouZone overview kind="finished" waits={finished} instead={waitActions} />
            {recovery}

            {recent.length > 0 && (
              <Section overview collapsible title="Recent work" aside={
                <Link to="/history" search={only ? { server: only } : {}} className={OVERVIEW_LINK}>History <ArrowUpRight aria-hidden="true" className="size-3.5" /></Link>
              }>
                <ul className="glass divide-y divide-border rounded-[0.875rem]">
                  {recent.map((session) => (
                    <PastRow key={session.id} session={session} {...actionsOf(session)} onResume={() => void quick.resume(session)} />
                  ))}
                </ul>
              </Section>
            )}

            {live === 0 && (
              <Section overview collapsible title="Live sessions">
                <LiveEmpty healthz={healthz} onLaunch={launch} />
              </Section>
            )}
          </div>

          {ownShown && home && (
            <div className="min-w-0 space-y-4 sm:space-y-5">
              {home.projects.length > 0 && (
                <Section overview collapsible title="Projects">
                  <ProjectList projects={home.projects} starters={starters} quick={quick} />
                </Section>
              )}
              {activity.length > 0 && (
                <Section overview collapsible title="Activity">
                  <div className="glass rounded-[0.875rem] p-1.5">
                    <ActivityFeed items={allActivity ? activity : activity.slice(0, ACTIVITY_SHOWN)} />
                    {activity.length > ACTIVITY_SHOWN && (
                      <Button size="sm" variant="ghost" className="mt-1 w-full text-xs text-muted-foreground" aria-expanded={allActivity} onClick={() => setAllActivity(!allActivity)}>
                        {allActivity ? 'Show less' : `Show ${activity.length - ACTIVITY_SHOWN} more`}
                      </Button>
                    )}
                  </div>
                </Section>
              )}
              <Section overview collapsible title="At a glance">
                <YardGlance home={home} />
              </Section>
            </div>
          )}
        </div>
      )}

      {unreadable > 0 && (
        <p className="px-1.5 text-sm text-muted-foreground">
          {plural(unreadable, 'record')} of your agents could not be read, so a session may wait without a sign here. Run{' '}
          <code className="font-mono text-foreground">helmyard doctor</code> on the machine that runs SessionBay.
        </p>
      )}

      {dialog}
      {launchOn !== null && <LaunchDialog server={launchOn} onClose={() => setLaunchOn(null)} />}
    </div>
  )
}

/** What the sessions report of their work. Each report leads to its session. */
function Reports({ snapshot: { progress, sessions, groups, pulls }, showPulls }: { snapshot: Snapshot; showPulls: boolean }) {
  const hasPulls = showPulls && pulls && countWords(pulls).length > 0
  if (progress.length === 0 && !hasPulls) return null
  return (
    <Section overview collapsible title="Progress" aside={progress.length > 0 && <span className="tabular-nums">{plural(progress.length, 'report')}</span>}>
      <div className="glass divide-y divide-border rounded-[0.875rem]">
        {progress.map((report) => {
          const session = sessions.find((s) => s.id === report.session)
          return (
            <ProgressPanel
              key={`${report.group_key} ${report.session ?? ''}`}
              progress={report}
              from={session ? sessionLabel(session) : groups.find((group) => group.key === report.group_key)?.title}
              ended={Boolean(report.session) && !session}
              apart
              compact
            />
          )
        })}
        {hasPulls && <PullsLine counts={pulls} />}
      </div>
    </Section>
  )
}

const OVERVIEW_LINK = 'inline-flex min-tap-44 items-center gap-1 rounded-md text-xs text-primary underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

function Problem({ text }: { text: string }) {
  return (
    <p role="alert" className="flex items-center gap-2 text-sm text-destructive-text">
      <AlertCircle aria-hidden="true" className="h-4 w-4 shrink-0" />
      {text}
    </p>
  )
}
