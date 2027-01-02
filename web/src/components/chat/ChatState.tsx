import { StateDot } from '@/components/StateDot'
import type { SessionState } from '@/api/types'
import { LOOKS } from '@/lib/sessionState'
import { countOf, formatDuration } from './chatBlocks'
import { useNow } from './useNow'

export const Spinner = () => (
  <span aria-hidden="true" className="h-3.5 w-3.5 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-current motion-reduce:animate-none" />
)

interface ChatStateProps {
  problem: string | null
  state: SessionState
  ended?: string
  starting: boolean
  /** What the agent does is known. Without the end of the conversation it is not. */
  known: boolean
  loaded: boolean
  waiting: boolean
  forMessage: boolean
  working: boolean
  since: number
  agents: number
  /** A button tells how many they are. */
  hasList: boolean
  /** The box below says that the agent waits for a message. */
  writes: boolean
}

/** ChatState says in one line what the agent does now. */
export function ChatState({ problem, state, ended, starting, known, loaded, waiting, forMessage, working, since, agents, hasList, writes }: ChatStateProps) {
  const now = useNow(working)
  const quiet = 'truncate text-muted-foreground'
  const helpers = agents > 0 && countOf(agents)
  if (problem) return <span className="truncate text-destructive-text" title={problem}>Not up to date. Trying again…</span>
  if (state === 'dead') return <span className={quiet}>{ended ?? 'This session has ended'}</span>
  if (starting) {
    return (
      <>
        <Spinner />
        <span className="truncate">Starting the agent…</span>
      </>
    )
  }
  if (state !== 'running') return <span className={quiet}>{state === 'pending' ? 'The session is starting' : 'The session is stopping'}</span>
  if (!known) return loaded ? <span className={quiet}>The latest messages are not loaded</span> : null
  if (working) {
    return (
      <>
        <StateDot tone={LOOKS.running.tone} label="" />
        <span>Working</span>
        {Number.isFinite(since) && <span className="tabular-nums text-muted-foreground" aria-hidden="true">{formatDuration(Math.max(1000, now - since))}</span>}
        {helpers && !hasList && <span className={quiet}>{helpers}</span>}
      </>
    )
  }
  if (waiting && !forMessage) {
    return (
      <>
        <StateDot tone={LOOKS.needs_you.tone} label="" />
        <span className="truncate">Waiting for your answer</span>
      </>
    )
  }
  if (helpers) {
    return (
      <>
        <StateDot tone={LOOKS.running.tone} label="" />
        <span className="truncate">{hasList ? 'Agents' : helpers} still working</span>
      </>
    )
  }
  return writes ? null : <span className={quiet}>Waiting for your next message</span>
}
