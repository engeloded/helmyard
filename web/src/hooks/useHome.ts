import { getHome } from '@/api/client'
import type { Home, Snapshot } from '@/api/types'
import { usePolled, type Polled } from './usePolled'

const EVERY_MS = 20_000

/** What of the snapshot changes the rest of the home page too: which sessions there are, how they
 *  stand and what waits. What an agent says meanwhile does not. */
export const homeStamp = (snapshot: Snapshot | null) =>
  snapshot
    ? [
        ...snapshot.sessions.map((s) => `${s.id} ${s.state} ${s.agent_exited} ${s.exit_code} ${s.activity}`),
        ...snapshot.needs_you.map((wait) => wait.key),
        snapshot.recovery_count,
      ].join('|')
    : ''

/** useHome reads what the home page shows beside the live sessions. */
export const useHome = (snapshot: Snapshot | null, changes: number): Polled<Home> => usePolled('home', `${homeStamp(snapshot)} ${changes}`, EVERY_MS, getHome)
