import type { ServerStatus } from '@/api/servers'
import type { Snapshot } from '@/api/types'
import { serverOf } from './serverRef'
import { isQuestion } from './sessionState'

/** Whether an agent asks something now, on a server that answers. */
export function isAsked(snapshot: Snapshot | null, servers?: ServerStatus[]): boolean {
  const isOnline = (server: string) => (servers?.find(({ key }) => key === server)?.state ?? 'online') === 'online'
  return snapshot?.needs_you?.some((wait) => isQuestion(wait) && isOnline(serverOf(wait.key))) ?? false
}
