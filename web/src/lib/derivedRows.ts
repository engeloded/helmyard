import type { LiveSession, Snapshot } from '@/api/types'

/** The session's row in the live snapshot, which holds those that have not ended. */
export function liveRowOf(snapshot: Snapshot | null, id: string): LiveSession | undefined {
  return snapshot?.sessions.find((row) => row.id === id)
}
