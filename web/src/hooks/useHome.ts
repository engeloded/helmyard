import { useMemo } from 'react'
import { getHistory, getHome } from '@/api/client'
import type { ServerStatus } from '@/api/servers'
import type { Home, PastSession, Snapshot } from '@/api/types'
import { usePolled, type Polled } from './usePolled'

const EVERY_MS = 20_000
/** Without other servers there is nothing to ask. */
const NEVER_MS = 2 ** 31 - 1

/** What of the snapshot changes the rest of the home page too: which sessions there are, how they
 *  stand and what waits. What an agent says meanwhile does not. */
export const homeStamp = (snapshot: Snapshot | null) =>
  snapshot
    ? [
        ...snapshot.sessions.map((s) => `${s.id} ${s.state} ${s.agent_exited} ${s.exit_code}`),
        ...snapshot.needs_you.map((wait) => wait.key),
        snapshot.recovery_count,
      ].join('|')
    : ''

/** useHome reads what the home page shows beside the live sessions. */
export const useHome = (snapshot: Snapshot | null, changes: number): Polled<Home> => usePolled('home', `${homeStamp(snapshot)} ${changes}`, EVERY_MS, getHome)

const RECENT = 6
const endedAt = (session: PastSession) => Date.parse(session.end?.at ?? session.updated_at)
const NONE: PastSession[] = []

/** useRecent is the work that ended last, here and on the servers that can be asked, or of `only` one of
 *  them. A server that does not answer is left out: the page says elsewhere that it is away. */
export function useRecent(own: PastSession[] = NONE, servers: ServerStatus[], only: string | null, snapshot: Snapshot | null, changes: number): PastSession[] {
  const asked = servers.filter(({ key, state, update }) => state === 'online' && !update && (only === null || only === key)).map(({ key }) => key)
  const { data } = usePolled(`recent ${asked.join(' ')}`, `${homeStamp(snapshot)} ${changes}`, asked.length > 0 ? EVERY_MS : NEVER_MS, async () => {
    const answers = await Promise.allSettled(asked.map((server) => getHistory({ state: 'dead', order: 'changed', page: 1, limit: RECENT }, server)))
    return answers.flatMap((answer) => (answer.status === 'fulfilled' ? answer.value.items : []))
  })
  return useMemo(() => [...(only ? NONE : own), ...(data ?? NONE)].sort((a, b) => endedAt(b) - endedAt(a)).slice(0, RECENT), [own, only, data])
}
