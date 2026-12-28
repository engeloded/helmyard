import type { Wait } from '@/api/types'
import type { DotTone } from '@/components/StateDot'
import type { ListedSession, ListServer } from '@/hooks/useSessionSource'
import { folderName } from './folderName'
import { pauseLabel } from './pause'
import { formatElapsed } from './relativeTime'
import { isBlocked, isWaiting } from './sessionOrder'
import { isShell, kindOf } from './sessionKind'
import { VERBS } from './verbs'

export interface SessionLine {
  tone: DotTone
  /** The state in words, for whoever does not see the dot. */
  state: string
  /** The time, or the word that stands in its place. */
  when: string
  /** What it asks, or else what it did last. */
  what: string
}

const clockOf = (iso: string) => new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

/** The heading above the row says already that it waits, so the line has room for the question itself. */
const asked = ({ asks, prompt, message }: Wait) => (asks === 'plan' ? message : prompt || message)

/** sessionLine is what a row of the list says of a session, beside its name. */
export function sessionLine(item: ListedSession, server?: ListServer): SessionLine {
  const { session, wait, stale } = item
  const { latest, paused, state, last_activity: active } = session
  const did = latest ? [latest.verb && VERBS[latest.verb], latest.text].filter(Boolean).join(' ') : isShell(session) ? `Shell in ${folderName(session.cwd)}` : kindOf(session)
  const line = (tone: DotTone, words: string, when: string, what = did) => ({ tone, state: words, when, what })
  if (stale) return line('away', 'not known', '', server?.lastSeen ? `Last seen ${clockOf(server.lastSeen)}` : 'Not reachable')
  if (wait && isWaiting(item)) return line('waiting', isBlocked(item) ? 'needs you' : 'finished', formatElapsed(wait.since), asked(wait))
  if (state === 'dead' || session.agent_exited) return line('ended', 'ended', 'ended')
  if (paused?.rate) return line('quiet', 'stopped', 'stopped', pauseLabel(paused))
  if (paused) return line('quiet', 'paused', 'paused', pauseLabel(paused))
  if (state !== 'running') return line('quiet', state, state === 'pending' ? 'starting' : state)
  return line('live', 'running', active ? formatElapsed(active) : '')
}
