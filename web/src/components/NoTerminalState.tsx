import { ShieldAlert } from 'lucide-react'
import { BayShore } from '@/components/scene/BayShore'
import type { Session } from '@/api/types'
import { isShell } from '@/lib/sessionKind'

/** Why a session has no terminal to open. */
export function noTerminalReason(session: Pick<Session, 'state' | 'resumable' | 'harness'>): string {
  if (session.state === 'pending') return 'The session is starting.'
  if (session.state === 'stopping') return 'The session is stopping.'
  if (session.state !== 'dead') return 'The session has no terminal yet.'
  if (session.resumable && isShell(session)) return 'This shell has ended. Resume it for a new shell in the same folder.'
  return session.resumable ? 'This session has ended. Resume it to continue the conversation.' : 'This session has ended.'
}

/** NoTerminalState stands in for a terminal that cannot be opened. */
export function NoTerminalState({ reason, isEnded = false }: { reason: string; isEnded?: boolean }) {
  return (
    <div
      role="status"
      data-no-terminal
      // Room under the words for the shore of an ended session: nothing is drawn behind them.
      className="relative flex flex-col items-center justify-center gap-3 overflow-hidden rounded-xl border border-dashed border-border/70 bg-muted/20 px-4 py-16 text-center has-[.bay-shore]:pb-44"
    >
      <ShieldAlert className="h-8 w-8 text-muted-foreground opacity-70" />
      <div className="text-sm text-foreground">No attachable terminal</div>
      <div className="max-w-md text-xs text-muted-foreground">{reason}</div>
      {isEnded ? <BayShore /> : null}
    </div>
  )
}
