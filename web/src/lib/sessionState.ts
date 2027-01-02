import type { Session, Snapshot, UsageLimit, Activity, Wait } from '@/api/types'
import type { DotTone } from '@/components/StateDot'
import type { BadgeProps } from '@/components/ui/badge'

/** How a session stands, as the pages show it. */
export type SessionView = 'needs_you' | 'finished' | 'running' | 'idle' | 'open' | 'paused' | 'starting' | 'stopping' | 'ended' | 'away'

/** Whether the agent cannot go on without an answer, as opposed to one that finished its turn. */
export const isQuestion = (wait?: Wait) => wait !== undefined && wait.asks !== 'message'

/** The wait of a session. A question goes before a finished turn: a held message can stand beside one. */
export function waitFor(snapshot: Snapshot | null | undefined, id: string): Wait | undefined {
  const waits = snapshot?.needs_you.filter((wait) => wait.ledger_id === id) ?? []
  return waits.find(isQuestion) ?? waits[0]
}

/**
 * shownOf is the snapshot that the pages show: one that runs is running, also when a turn of it ended and has not
 * been seen. Only the bell still lists that turn, which is news to the pages once nothing runs.
 */
export function shownOf(snapshot: Snapshot | null): Snapshot | null {
  const running = new Set(snapshot?.sessions.flatMap((s) => (s.activity === 'working' ? [s.id] : [])))
  const isHidden = (wait: Wait) => !isQuestion(wait) && wait.ledger_id !== undefined && running.has(wait.ledger_id)
  return snapshot?.needs_you.some(isHidden) ? { ...snapshot, needs_you: snapshot.needs_you.filter((wait) => !isHidden(wait)) } : snapshot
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

/** The one look of each state, on every surface: the dot (StateDot), the word, and the Badge that says it.
 *  The table of docs/design.md, which sessionLooks.test.tsx pins. */
export const LOOKS: Record<SessionView, { tone: DotTone; label: string; badge: NonNullable<BadgeProps['variant']> }> = {
  needs_you: { tone: 'waiting', label: 'needs you', badge: 'warning' },
  finished: { tone: 'finished', label: 'finished', badge: 'news' },
  running: { tone: 'live', label: 'running', badge: 'running' },
  idle: { tone: 'idle', label: 'idle', badge: 'muted' },
  open: { tone: 'idle', label: 'open', badge: 'muted' },
  paused: { tone: 'quiet', label: 'paused', badge: 'muted' },
  starting: { tone: 'quiet', label: 'starting', badge: 'muted' },
  stopping: { tone: 'quiet', label: 'stopping', badge: 'muted' },
  ended: { tone: 'ended', label: 'ended', badge: 'muted' },
  away: { tone: 'away', label: 'not known', badge: 'muted' },
}

/** The sessions that need an answer. */
export const questionsOf = (snapshot: Snapshot | null | undefined): ReadonlySet<string> =>
  new Set(snapshot?.needs_you.filter(isQuestion).flatMap((wait) => wait.ledger_id ?? []))

/** The sessions with a finished turn that the user has not seen, and nothing to answer. */
export function finishedOf(snapshot: Snapshot | null | undefined): ReadonlySet<string> {
  const questions = questionsOf(snapshot)
  return new Set(snapshot?.needs_you.flatMap((wait) => (wait.ledger_id && !questions.has(wait.ledger_id) ? [wait.ledger_id] : [])))
}

/** What the terminal's keys on a phone need to know of a session. Working is a turn that runs, not
 *  what was left running. What nothing tells is neither working nor idle. With `held` the activity is that of a moment
 *  ago: it is not taken for idle. */
export function terminalAgent(session: Session | null | undefined, activity?: Activity, wait?: Wait, stale?: boolean, held?: boolean, leftRunning?: boolean) {
  const harness = !session || session.agent_exited ? 'shell' as const : session.harness
  const isKnown = Boolean(session) && !stale && !isQuestion(wait)
  const working = isKnown && activity === 'working' && !leftRunning
  return { harness, working, idle: isKnown && !held && !working && (activity === 'idle' || activity === 'finished' || Boolean(leftRunning)) }
}
