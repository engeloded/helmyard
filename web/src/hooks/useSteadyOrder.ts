import { useRef } from 'react'
import { arrange, keepOrder, waitKeys, type ListGroup } from '@/lib/sessionOrder'
import type { Listed, ListedSession } from './useSessionSource'

interface Kept {
  of: string | null
  groups: ListGroup[]
  /** What waited then. */
  waits: ReadonlySet<string>
  refs: ReadonlySet<string>
}

/** useSteadyOrder is the order of the list. While it has to stay still, only the words of its rows
 *  change, except for new sessions or waits, which show at once. `of` names the list, so that another one is never
 *  held to this one's order, and `all` has the news also of sessions that are not in it any more. */
export function useSteadyOrder(listed: Listed, isStill: boolean, of: string | null, all: ListedSession[] = listed.sessions): ListGroup[] {
  const kept = useRef<Kept>(undefined)
  const waits = waitKeys(listed)
  const was = kept.current
  if (was && isStill && was.of === of && was.groups.length > 0 && waits.every((key) => was.waits.has(key)) && listed.sessions.every(({ ref }) => was.refs.has(ref))) {
    return keepOrder(was.groups, all)
  }
  kept.current = { of, groups: arrange(listed), waits: new Set(waits), refs: new Set(listed.sessions.map(({ ref }) => ref)) }
  return kept.current.groups
}
