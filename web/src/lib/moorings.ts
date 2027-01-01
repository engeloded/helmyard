import type { ServerStatus } from '@/api/servers'
import type { Snapshot } from '@/api/types'
import { serverOf } from './serverRef'
import { viewOf, waitFor } from './sessionState'

export const MOORING_COUNT = 8

/** The boats of the scene behind the app (Cove.tsx): one for each open session on a server that answers,
 *  at most as many as there are moorings, and how many of them run. */
export function moorings(snapshot: Snapshot | null, servers?: ServerStatus[]): { boats: number; running: number } {
  const isAway = (ref: string) => (servers?.find(({ key }) => key === serverOf(ref))?.state ?? 'online') !== 'online'
  const views = snapshot?.sessions.map((session) => viewOf(session, waitFor(snapshot, session.id), isAway(session.id))) ?? []
  const open = views.filter((view) => view !== 'ended' && view !== 'away')
  const boats = Math.min(open.length, MOORING_COUNT)
  return { boats, running: Math.min(open.filter((view) => view === 'running').length, boats) }
}
