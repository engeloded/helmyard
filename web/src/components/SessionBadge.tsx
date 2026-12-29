import type { UsageLimit } from '@/api/types'
import { agentFailed } from '@/lib/agentEnd'
import { pauseLabel, pauseText } from '@/lib/pause'
import { LOOKS, type SessionView } from '@/lib/sessionState'
import { Badge } from './ui/badge'

/** SessionBadge says what the state beside it does not: that the session waits for the user or has
 *  finished, that a usage limit stopped it, or that its agent has ended and left a shell. */
export function SessionBadge({ view, agentExited, exitCode, paused }: { view?: SessionView; agentExited: boolean; exitCode?: number; paused?: UsageLimit }) {
  return (
    <div className="flex flex-wrap items-center gap-1">
      {agentExited && <Badge variant="muted" className="text-xs">{agentFailed({ agent_exited: agentExited, exit_code: exitCode }) ? `agent ended, status ${exitCode}` : 'agent ended'}</Badge>}
      {paused && <Badge variant="secondary" className="text-xs" title={pauseText(paused)}>{pauseLabel(paused)}</Badge>}
      {view === 'needs_you' && <Badge variant="warning" className="text-xs">{LOOKS[view].label}</Badge>}
      {view === 'finished' && <Badge variant="news" className="text-xs">{LOOKS[view].label}</Badge>}
    </div>
  )
}
