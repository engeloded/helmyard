import type { Wait } from '@/api/types'
import type { DotTone } from '@/components/StateDot'
import type { ListedSession, ListServer } from '@/hooks/useSessionSource'
import { folderName } from './folderName'
import { pauseLabel } from './pause'
import { formatElapsed } from './relativeTime'
import { isShell, kindOf } from './sessionKind'
import { LOOKS, viewOf } from './sessionState'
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
  const { latest, paused, last_activity: active } = session
  const did = latest ? [latest.verb && VERBS[latest.verb], latest.text].filter(Boolean).join(' ') : isShell(session) ? `Shell in ${folderName(session.cwd)}` : kindOf(session)
  const view = viewOf(session, wait, stale)
  const { tone, label } = LOOKS[view]
  const line = (when: string, what = did, state = label) => ({ tone, state, when, what })
  if (view === 'away') return line('', server?.lastSeen ? `Last seen ${clockOf(server.lastSeen)}` : 'Not reachable')
  if (wait && (view === 'needs_you' || view === 'finished')) return line(formatElapsed(wait.since), asked(wait))
  if (view === 'paused' && paused) {
    const words = paused.rate ? 'stopped' : label
    return line(words, pauseLabel(paused), words)
  }
  if (view === 'ended' || view === 'starting' || view === 'stopping') return line(label)
  return line(active ? formatElapsed(active) : '')
}
