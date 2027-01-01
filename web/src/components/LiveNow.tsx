import { Link } from '@tanstack/react-router'
import { Activity, SquareTerminal, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { EndSessionDialog } from '@/components/EndSessionDialog'
import { ServerLabel } from '@/components/ServerLabel'
import { StateDot } from '@/components/StateDot'
import type { LiveSession } from '@/api/types'
import { knownWaits, useAway } from '@/hooks/useAway'
import { useLeaveEnded } from '@/hooks/useToList'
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
 *  left out, unless it waits for the user. Each has a button that ends it, after a question. */
export function LiveNow({ side }: { side: 'top' | 'bottom' }) {
  const { snapshot: all, toast } = useShell()
  const isAway = useAway()
  const snapshot = all && knownWaits(all, isAway)
  const leaveEnded = useLeaveEnded()
  // Apart from the menu, which closes, and there also when that was the last session.
  const [closing, setClosing] = useState<LiveSession | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const dialog = closing && (
    <EndSessionDialog session={closing} returnFocus={trigger} open onClose={() => setClosing(null)} onToast={toast} onSuccess={(ended) => ended && leaveEnded(closing.id)} />
  )
  // The dialog keeps its place in the tree, else it would begin anew, with its kill forgotten.
  if (!snapshot || snapshot.sessions.length === 0) return <>{null}{dialog}</>
  const byId = new Map(snapshot.sessions.map((s) => [s.id, s]))
  const waiting = questionsOf(snapshot)
  const finished = finishedOf(snapshot)
  const shown = (id: string) => {
    const session = byId.get(id)
    return session && (!session.helper_of || waiting.has(id) || finished.has(id)) ? session : []
  }
  const grouped = new Set(snapshot.groups.flatMap((group) => group.session_ids))
  const alone = snapshot.sessions.flatMap((s) => (grouped.has(s.id) || [shown(s.id)].flat().length === 0 ? [] : s.id))
  // Those in no group come last, under a title of their own.
  const parts = [...snapshot.groups, ...(alone.length > 0 ? [{ key: '', title: 'Other sessions', session_ids: alone }] : [])]
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Tip label="Live now">
            <Button ref={trigger} variant="ghost" className="gap-2 px-3.5" aria-label={waiting.size > 0 ? `Live now, ${waiting.size} waiting` : 'Live now'}>
              <Activity aria-hidden="true" className="h-4 w-4" />
              <span className="tabular-nums">{snapshot.sessions.filter((s) => !s.agent_exited && !isAway(s.id)).length}</span>
              {waiting.size > 0 && <StateDot tone="waiting" label={`${waiting.size} waiting`} />}
            </Button>
          </Tip>
        </DropdownMenuTrigger>
        <DropdownMenuContent side={side} sideOffset={12} align="center" className="max-h-[min(70vh,34rem)] w-80 overflow-y-auto p-2">
          {parts.map((group) => (
            <div key={group.key} role="group" aria-label={group.title} className="py-1">
              <p className="flex gap-2 px-2 pb-1 text-xs text-muted-foreground">
                <span className="min-w-0 truncate">{group.title}</span>
                {group.key && <ServerLabel of={group.key} className="ml-auto" />}
              </p>
              {group.session_ids.flatMap(shown).map((session) => (
                <div key={session.id} className="flex items-center gap-0.5">
                  <DropdownMenuItem asChild>
                    <Link
                      to="/sessions/$sessionId"
                      params={{ sessionId: session.id }}
                      className="min-tap-44 min-w-0 flex-1 cursor-pointer gap-2.5"
                      activeProps={{ className: 'bg-accent' }}
                    >
                      <Dot session={session} view={viewOf(session, waitFor(snapshot, session.id), isAway(session.id))} />
                      <span className="min-w-0 truncate font-medium">{sessionLabel(session)}</span>
                      {isShell(session) && <SquareTerminal aria-label="shell" className="ml-auto h-4 w-4 shrink-0 text-muted-foreground" />}
                    </Link>
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    aria-label={`End session ${sessionLabel(session)}`}
                    disabled={session.state === 'stopping'}
                    className="min-tap-44 shrink-0 cursor-pointer justify-center px-2 text-muted-foreground"
                    onSelect={() => setClosing(session)}
                  >
                    <X aria-hidden="true" className="h-4 w-4" />
                  </DropdownMenuItem>
                </div>
              ))}
            </div>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {dialog}
    </>
  )
}
