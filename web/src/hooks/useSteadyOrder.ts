import { useRef } from 'react'
import { ARRIVALS, arrange, inOrder, keepOrder, waitKeys, type ListSection } from '@/lib/sessionOrder'
import type { Listed, ListedSession } from './useSessionSource'

interface Kept {
  of: string | null
  sections: ListSection[]
  /** What waited then. */
  waits: ReadonlySet<string>
}

/** While the list is held, keep its order and put newly opened sessions at the end. A new wait goes
 *  to the top at once, with its whole group. `of` names the scope, and `all` includes rows that may have
 *  become hidden. */
export function useSteadyOrder(listed: Listed, isStill: boolean, of: string | null, all: ListedSession[] = listed.sessions): ListSection[] {
  const kept = useRef<Kept>(undefined)
  const waits = waitKeys(listed)
  const was = kept.current
  if (was && isStill && was.of === of && waits.every((key) => was.waits.has(key))) {
    const held = keepOrder(was.sections, all)
    if (held.length > 0) {
      const shown = new Set(inOrder(held).map(({ ref }) => ref))
      const arrivals = listed.sessions.filter(({ ref }) => !shown.has(ref))
      const added = arrange({ sessions: arrivals, outside: [] }).flatMap(({ blocks }) => blocks)
      if (added.length === 0) return held
      const previous = held.find(({ key }) => key === ARRIVALS)?.blocks ?? []
      // A group can arrive in more than one batch, and no two blocks have one id.
      const ids = new Set(previous.map(({ id }) => id))
      const sections = [
        ...held.filter(({ key }) => key !== ARRIVALS),
        { key: ARRIVALS, title: 'New sessions', waits: false, blocks: [...previous, ...added.map((block) => (ids.has(block.id) ? { ...block, id: `${block.id} ${block.items[0].ref}` } : block))], outside: [] },
      ]
      kept.current = { ...was, sections }
      return sections
    }
  }
  kept.current = { of, sections: arrange(listed), waits: new Set(waits) }
  return kept.current.sections
}
