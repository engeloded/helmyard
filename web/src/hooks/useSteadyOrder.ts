import { useRef } from 'react'
import { arrange, keepOrder, type ListGroup } from '@/lib/sessionOrder'
import type { Listed } from './useSessionSource'

/** useSteadyOrder is the order of the list. While it has to stay still, only the words of its rows
 *  change. `of` names the list, so that another one is never held to this one's order. */
export function useSteadyOrder(listed: Listed, isStill: boolean, of: string | null): ListGroup[] {
  const kept = useRef<{ of: string | null; groups: ListGroup[] }>(undefined)
  const held = isStill && kept.current?.of === of && kept.current.groups.length > 0
  if (!held) kept.current = { of, groups: arrange(listed) }
  const { groups } = kept.current!
  return held ? keepOrder(groups, listed.sessions) : groups
}
