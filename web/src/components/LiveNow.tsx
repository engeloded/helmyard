import { Link } from '@tanstack/react-router'
import { Activity, SquareTerminal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { ServerLabel } from '@/components/ServerLabel'
import { StateDot } from '@/components/StateDot'
import type { LiveSession } from '@/api/types'
import { knownWaits, useAway } from '@/hooks/useAway'
import { pauseLabel } from '@/lib/pause'
import { isShell } from '@/lib/sessionKind'
import { sessionLabel } from '@/lib/sessionName'
import { finishedOf, LOOKS, questionsOf, viewOf, waitFor, type SessionView } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'
import { Tip } from '@/components/ui/tip'

function Dot({ session, view }: { session: LiveSession; view: SessionView }) {
  const { tone, label } = LOOKS[view]
  return <StateDot tone={tone} label={view === 'paused' && session.paused ? pauseLabel(session.paused) : view === 'ended' && session.agent_exited ? 'agent ended' : label} />
}

/** LiveNow opens the list of what runs, in the groups of the home page, from any page. A helper is
 *  left out, unless it waits for the user. */
export function LiveNow({ side }: { side: 'top' | 'bottom' }) {
  const { snapshot: all } = useShell()
  const isAway = useAway()
  const snapshot = all && knownWaits(all, isAway)
  if (!snapshot || snapshot.sessions.length === 0) return null
  const byId = new Map(snapshot.sessions.map((s) => [s.id, s]))
  const waiting = questionsOf(snapshot)
  const finished = finishedOf(snapshot)
  const shown = (id: string) => {
    const session = byId.get(id)
    return session && (!session.helper_of || waiting.has(id) || finished.has(id)) ? session : []
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="Live now">
          <Button variant="ghost" className="gap-2 px-3.5" aria-label={waiting.size > 0 ? `Live now, ${waiting.size} waiting` : 'Live now'}>
            <Activity aria-hidden="true" className="h-4 w-4" />
            <span className="tabular-nums">{snapshot.sessions.filter((s) => !s.agent_exited && !isAway(s.id)).length}</span>
            {waiting.size > 0 && <StateDot tone="waiting" label={`${waiting.size} waiting`} />}
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent side={side} sideOffset={12} align="center" className="max-h-[min(70vh,34rem)] w-80 overflow-y-auto p-2">
        {snapshot.groups.map((group) => (
          <div key={group.key} role="group" aria-label={group.title} className="py-1">
            <p className="flex gap-2 px-2 pb-1 text-xs text-muted-foreground">
              <span className="min-w-0 truncate">{group.title}</span>
              <ServerLabel of={group.key} className="ml-auto" />
            </p>
            {group.session_ids.flatMap(shown).map((session) => (
              <DropdownMenuItem key={session.id} asChild>
                <Link
                  to="/sessions/$sessionId"
                  params={{ sessionId: session.id }}
                  className="min-tap-44 cursor-pointer gap-2.5"
                  activeProps={{ className: 'bg-accent' }}
                >
                  <Dot session={session} view={viewOf(session, waitFor(snapshot, session.id), isAway(session.id))} />
                  <span className="min-w-0 truncate font-medium">{sessionLabel(session)}</span>
                  {isShell(session) && <SquareTerminal aria-label="shell" className="ml-auto h-4 w-4 shrink-0 text-muted-foreground" />}
                </Link>
              </DropdownMenuItem>
            ))}
          </div>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
