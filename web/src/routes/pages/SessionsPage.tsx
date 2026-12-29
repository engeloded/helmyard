import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { LiveGroups, waitingIn } from '@/components/GroupList'
import { ServerFilter } from '@/components/home/ServerFilter'
import { LaunchDialog } from '@/components/LaunchDialog'
import { LiveEmpty } from '@/components/LiveEmpty'
import { NeedsYouZone } from '@/components/NeedsYouZone'
import { Section } from '@/components/Section'
import { useSessionDialogs, type ActionsOf } from '@/components/SessionDialogs'
import { SessionListContent } from '@/components/simple/SessionList'
import { buttonVariants } from '@/components/ui/button'
import { YardSummary } from '@/components/YardSummary'
import { useListPlace } from '@/hooks/useListPlace'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useRosterSnapshot } from '@/hooks/useRosterSnapshot'
import { plural } from '@/lib/plural'
import { useSidebarLayout } from '@/lib/view'
import { IN_PANE } from '@/lib/workspace/pane'
import { useShell } from '../shellContext'

/** The complete roster, with the compact list on narrow screens and group details where they fit. */
export function SessionsPage() {
  const { snapshot, healthz, toast, servers } = useShell()
  // The compact and detailed lists remount on resize, but their dialogs stay with the page.
  const { actionsOf, dialog } = useSessionDialogs(toast, () => {}, servers)
  const [launchOn, setLaunchOn] = useState<string | null>(null)
  const hasSidebar = useSidebarLayout()
  const compact = !hasSidebar && !IN_PANE
  usePageTitle('Sessions')
  useListPlace(compact)
  return (
    <div className="space-y-3" data-plain={compact || undefined}>
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-lg font-semibold">Sessions</h1>
        <Link to="/history" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>Session history</Link>
      </div>
      {compact
        ? <SessionListContent isPhone actionsOf={actionsOf} onNew={(server = '') => setLaunchOn(server)} />
        : <DetailedSessions actionsOf={actionsOf} onNew={() => setLaunchOn('')} />}
      {compact && snapshot?.sessions.length === 0 && snapshot.needs_you.length === 0 && (
        <LiveEmpty healthz={healthz} onLaunch={() => setLaunchOn('')} />
      )}
      {dialog}
      {launchOn !== null && <LaunchDialog server={launchOn} onClose={() => setLaunchOn(null)} />}
    </div>
  )
}

function DetailedSessions({ actionsOf, onNew }: { actionsOf: ActionsOf; onNew: () => void }) {
  const { healthz } = useShell()
  const { snapshot, only, onOnly, questions, finished } = useRosterSnapshot()
  const waitActions = snapshot ? { snapshot, actionsOf } : undefined
  const live = snapshot?.sessions.length ?? 0
  const waiting = waitingIn(snapshot)
  const others = snapshot?.sessions.filter((s) => !waiting.has(s.id)) ?? []
  const ended = others.filter((s) => s.agent_exited).length
  const running = others.length - ended
  const count = [running > 0 && plural(running, others.length < live ? 'other session' : 'session'), ended > 0 && `${ended} ended`].filter(Boolean).join(', ')
  return (
    <div className="space-y-6">
      <ServerFilter only={only} onOnly={onOnly} />
      <YardSummary snapshot={snapshot} />
      <NeedsYouZone waits={questions} instead={waitActions} />
      <NeedsYouZone kind="finished" waits={finished} instead={waitActions} />
      {snapshot && (live === 0 || others.length > 0) && (
        <Section title="Live" aside={live > 0 && <span className="tabular-nums">{count}</span>}>
          {live === 0 ? <LiveEmpty healthz={healthz} onLaunch={onNew} /> : <LiveGroups snapshot={snapshot} actionsOf={actionsOf} />}
        </Section>
      )}
    </div>
  )
}
