import { useMemo, useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { AlertCircle, Search } from 'lucide-react'
import { ActivityFeed } from '@/components/ActivityFeed'
import { LiveGroups } from '@/components/GroupList'
import { HomeClock } from '@/components/home/HomeClock'
import { ServerFilter } from '@/components/home/ServerFilter'
import { ProjectList } from '@/components/home/ProjectList'
import { Welcome } from '@/components/home/Welcome'
import { YardGlance } from '@/components/home/YardGlance'
import { LaunchDialog } from '@/components/LaunchDialog'
import { LiveEmpty } from '@/components/LiveEmpty'
import { NeedsYouZone } from '@/components/NeedsYouZone'
import { PastRow } from '@/components/PastRow'
import { RecoveryList } from '@/components/RecoveryList'
import { Section } from '@/components/Section'
import { useSessionDialogs } from '@/components/SessionDialogs'
import { Button } from '@/components/ui/button'
import { YardSummary } from '@/components/YardSummary'
import { useHome } from '@/hooks/useHome'
import { usePageTitle } from '@/hooks/usePageTitle'
import { startersOf, useAgents, useQuickStart } from '@/hooks/useQuickStart'
import { plural } from '@/lib/plural'
import { onlyServer } from '@/lib/serverRef'
import { SHORTCUT } from '@/lib/shortcut'
import { useShell } from '../shellContext'

/** How much of the activity stands there before the user asks for all. */
const ACTIVITY_SHOWN = 10

/** The home page: what needs the user, what runs, what ended lately, where to start something, and
 *  what happened meanwhile. */
export function HomePage() {
  const { snapshot: all, servers = [], healthz, toast, error, openPalette } = useShell()
  const navigate = useNavigate()
  const { server: asked } = useSearch({ strict: false })
  // A server that is no longer there hides nothing.
  const only = asked !== undefined && servers.length > 0 && (asked === '' || servers.some((s) => s.key === asked)) ? asked : null
  const snapshot = useMemo(() => (all && only !== null ? onlyServer(all, only) : all), [all, only])
  // What stands beside the live sessions is only of this server.
  const ownShown = only === null || only === ''
  const [launchOpen, setLaunchOpen] = useState(false)
  const [allActivity, setAllActivity] = useState(false)
  // Bumped after an action of this page: a deleted ended session changes no snapshot.
  const [changes, setChanges] = useState(0)
  const changed = () => setChanges((n) => n + 1)
  const { actionsOf, dialog } = useSessionDialogs(toast, changed, servers)
  const { data: home, error: homeError } = useHome(all, changes)
  const agents = useAgents()
  const starters = startersOf(agents)
  const quick = useQuickStart()
  const waits = snapshot?.needs_you ?? []
  usePageTitle(waits.length > 0 ? `(${waits.length}) Sessions` : 'Sessions')

  const live = snapshot?.sessions.length ?? 0
  const ended = snapshot?.sessions.filter((s) => s.agent_exited).length ?? 0
  const isNew = home?.sessions === 0 && all?.sessions.length === 0 && servers.length === 0
  const unreadable = snapshot?.unparseable_count ?? 0
  const activity = home?.activity ?? []

  return (
    <div className="space-y-6">
      <h1 className="sr-only">Sessions</h1>
      {/* Not before the daemon says whether it is wanted, so that a hidden one never flashes. */}
      {healthz && healthz.clock !== false && <HomeClock />}
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <YardSummary snapshot={snapshot} />
        <Button variant="outline" className="h-11 w-full justify-start gap-2.5 px-4 text-muted-foreground md:mt-2 md:w-72" onClick={openPalette}>
          <Search aria-hidden="true" className="h-4 w-4" />
          Search or start anything
          <kbd className="ml-auto text-xs pointer-coarse:hidden">{SHORTCUT}</kbd>
        </Button>
      </div>

      <ServerFilter only={only} onOnly={(server) => void navigate({ to: '.', search: server === null ? {} : { server }, replace: true })} />

      <NeedsYouZone waits={waits} />

      {error && !snapshot && <Problem text={error} />}
      {homeError && !home && <Problem text={homeError} />}
      {!snapshot && !error && <p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Loading…</p>}

      {isNew && <Welcome healthz={healthz} agents={agents} projects={home.projects} starters={starters} quick={quick} onLaunch={() => setLaunchOpen(true)} />}

      {snapshot && !isNew && (
        <div className="grid items-start gap-x-6 gap-y-7 xl:grid-cols-[minmax(0,1fr)_22rem]">
          <div className="min-w-0 space-y-7">
            <Section title="Live" aside={live > 0 && <span className="tabular-nums">{[live > ended && plural(live - ended, 'session'), ended > 0 && `${ended} ended`].filter(Boolean).join(', ')}</span>}>
              {live === 0 ? <LiveEmpty healthz={healthz} onLaunch={() => setLaunchOpen(true)} /> : <LiveGroups snapshot={snapshot} actionsOf={actionsOf} />}
            </Section>

            {ownShown && snapshot.recovery_count > 0 && (
              <Section title="To recover" aside={<span className="tabular-nums">{plural(snapshot.recovery_count, 'session')}</span>}>
                <RecoveryList stamp={`${snapshot.recovery_count} ${changes}`} onChanged={changed} />
              </Section>
            )}

            {ownShown && home && home.recent.length > 0 && (
              <Section title="Recent work" aside={<HistoryLink />}>
                <ul className="glass divide-y divide-border rounded-[1.375rem]">
                  {home.recent.map((session) => (
                    <PastRow key={session.id} session={session} {...actionsOf(session)} onResume={() => void quick.resume(session)} />
                  ))}
                </ul>
              </Section>
            )}
          </div>

          {ownShown && home && (
            <div className="grid min-w-0 items-start gap-x-6 gap-y-7 md:grid-cols-2 xl:grid-cols-1">
              <Section title="At a glance">
                <YardGlance home={home} />
              </Section>
              {home.projects.length > 0 && (
                <Section title="Projects" className="md:row-span-2 xl:row-span-1">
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
      {launchOpen && <LaunchDialog onClose={() => setLaunchOpen(false)} />}
    </div>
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
