import type { Bell, Wait } from '@/api/types'

/** Whether a bell tells of a wait, which ends with the user's answer. A usage limit and a message
 *  that did not arrive stay until they are dismissed, and so does the news of a new device. The daemon takes
 *  down that of a pull request itself. */
const tellsOfWait = (bell: Bell) => bell.asks !== 'limit' && bell.asks !== 'new_device' && !bell.asks.startsWith('pr_') && !(bell.asks === 'message' && bell.session_id === '')

/** The bells whose question is still open. All of them while nobody can tell what waits, and so those
 *  of a server until its live list has been here: `listed` are the keys of the others. */
export function openBells(bells: Bell[], waits: Wait[] | null | undefined, listed: string[] = []): Bell[] {
  if (!waits) return bells
  const isOf = (bell: Bell) => (wait: Wait) =>
    bell.key ? wait.key === bell.key : wait.asks === bell.asks && (bell.ledger_id ? wait.ledger_id === bell.ledger_id : wait.session_id === bell.session_id)
  return bells.filter((bell) => !tellsOfWait(bell) || (bell.server && !listed.includes(bell.server)) || waits.some(isOf(bell)))
}
