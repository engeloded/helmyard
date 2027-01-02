import type { UsageLimit } from '@/api/types'
import { agentFailed } from '@/lib/agentEnd'
import { pauseLabel, pauseText } from '@/lib/pause'
import { LOOKS, type SessionView } from '@/lib/sessionState'
import { Badge } from './ui/badge'

/** SessionBadge says what the state beside it does not: that the session waits for the user or has
 *  finished, that a usage limit stopped it, or that its agent has ended and left a shell. */
export function SessionBadge({ view, agentExited, exitCode, paused, compact = false }: { view?: SessionView; agentExited: boolean; exitCode?: number; paused?: UsageLimit; compact?: boolean }) {
  const badgeClass = compact ? 'block min-w-0 truncate text-xs' : 'text-xs'
  return (
    <div className={compact ? 'flex min-w-0 items-center gap-1' : 'flex flex-wrap items-center gap-1'}>
      {agentExited && <Badge variant={LOOKS.ended.badge} className={badgeClass}>{agentFailed({ agent_exited: agentExited, exit_code: exitCode }) ? `agent ended, status ${exitCode}` : 'agent ended'}</Badge>}
      {paused && <Badge variant={LOOKS.paused.badge} className={badgeClass} title={pauseText(paused)}>{pauseLabel(paused)}</Badge>}
      {view === 'needs_you' && <Badge variant={LOOKS[view].badge} className={badgeClass}>{LOOKS[view].label}</Badge>}
      {view === 'finished' && <Badge variant={LOOKS[view].badge} className={badgeClass}>{LOOKS[view].label}</Badge>}
    </div>
  )
}
