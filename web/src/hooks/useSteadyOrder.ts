import { useRef } from 'react'
import { arrange, inOrder, keepOrder, waitKeys, type ListGroup } from '@/lib/sessionOrder'
import type { Listed, ListedSession } from './useSessionSource'

interface Kept {
  of: string | null
  groups: ListGroup[]
  /** What waited then. */
  waits: ReadonlySet<string>
}

const ARRIVALS = 'new sessions'

/** While the list is held, keep its order and put newly opened sessions at the end. A new wait goes
 *  to the top at once. `of` names the scope, and `all` includes rows that may have become hidden. */
export function useSteadyOrder(listed: Listed, isStill: boolean, of: string | null, all: ListedSession[] = listed.sessions): ListGroup[] {
  const kept = useRef<Kept>(undefined)
  const waits = waitKeys(listed)
  const was = kept.current
  if (was && isStill && was.of === of && waits.every((key) => was.waits.has(key))) {
    const held = keepOrder(was.groups, all)
    if (held.length > 0) {
      const shown = new Set(inOrder(held).map(({ ref }) => ref))
      const arrivals = listed.sessions.filter(({ ref }) => !shown.has(ref))
      const added = arrange({ sessions: arrivals, outside: [] }).flatMap(({ blocks }) => blocks)
      if (added.length === 0) return held
      const previous = held.find(({ key }) => key === ARRIVALS)
      const groups = [
        ...held.filter(({ key }) => key !== ARRIVALS),
        { key: ARRIVALS, title: 'New sessions', waits: false, blocks: [...(previous?.blocks ?? []), ...added], outside: [] },
      ]
      kept.current = { ...was, groups }
      return groups
    }
  }
  kept.current = { of, groups: arrange(listed), waits: new Set(waits) }
  return kept.current.groups
}
