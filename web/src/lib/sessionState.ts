import type { ServerStatus } from '@/api/servers'
import type { Session, Snapshot, UsageLimit, Activity, Wait } from '@/api/types'
import type { DotTone } from '@/components/StateDot'
import { serverOf } from './serverRef'

/** How a session stands, as the pages show it. */
export type SessionView = 'needs_you' | 'finished' | 'running' | 'idle' | 'open' | 'paused' | 'starting' | 'stopping' | 'ended' | 'away'

/** Whether the agent cannot go on without an answer, as opposed to one that finished its turn. */
export const isQuestion = (wait?: Wait) => wait !== undefined && wait.asks !== 'message'

/** The wait of a session. A question goes before a finished turn: a held message can stand beside one. */
export function waitFor(snapshot: Snapshot | null | undefined, id: string): Wait | undefined {
  const waits = snapshot?.needs_you.filter((wait) => wait.ledger_id === id) ?? []
  return waits.find(isQuestion) ?? waits[0]
}

/** Whether the server of a session does not answer, so that what is known of it can be old. */
export const isAway = (ref: string, servers?: ServerStatus[]) => {
  const key = serverOf(ref)
  return key !== '' && Boolean(servers?.some((server) => server.key === key && server.state !== 'online'))
}

/**
 * viewOf is the one place that says how a session stands. That something waits comes from its wait, so
 * that an older server works too; whether it runs or is idle comes from what the server tells.
 */
export function viewOf(session: Session & { activity?: Activity; paused?: UsageLimit }, wait?: Wait, stale?: boolean): SessionView {
  if (stale) return 'away'
  if (isQuestion(wait)) return 'needs_you'
  if (session.state === 'dead' || session.agent_exited) return 'ended'
  if (session.paused) return 'paused'
  if (session.state === 'pending') return 'starting'
  if (session.state === 'stopping') return 'stopping'
  if (wait) return 'finished'
  if (session.activity === 'working') return 'running'
  // A finished turn that is told without its wait has been seen.
  return session.activity === 'idle' || session.activity === 'finished' ? 'idle' : 'open'
}

export const LOOKS: Record<SessionView, { tone: DotTone; label: string }> = {
  needs_you: { tone: 'waiting', label: 'needs you' },
  finished: { tone: 'finished', label: 'finished' },
  running: { tone: 'live', label: 'running' },
  idle: { tone: 'idle', label: 'idle' },
  open: { tone: 'idle', label: 'open' },
  paused: { tone: 'quiet', label: 'paused' },
  starting: { tone: 'quiet', label: 'starting' },
  stopping: { tone: 'quiet', label: 'stopping' },
  ended: { tone: 'ended', label: 'ended' },
  away: { tone: 'away', label: 'not known' },
}

/** The sessions that need an answer. */
export const questionsOf = (snapshot: Snapshot | null | undefined): ReadonlySet<string> =>
  new Set(snapshot?.needs_you.filter(isQuestion).flatMap((wait) => wait.ledger_id ?? []))

/** The sessions with a finished turn that the user has not seen, and nothing to answer. */
export function finishedOf(snapshot: Snapshot | null | undefined): ReadonlySet<string> {
  const questions = questionsOf(snapshot)
  return new Set(snapshot?.needs_you.flatMap((wait) => (wait.ledger_id && !questions.has(wait.ledger_id) ? [wait.ledger_id] : [])))
}
