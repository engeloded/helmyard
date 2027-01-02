import { useEffect, useRef } from 'react'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { parseTasksSearch } from '@/lib/tasks/search'

/** Where there is no room for a list and a ticket, "Tickets" goes back to the list's own entry of the history,
 *  over all tickets that were opened from it: any other step would have Back show one of them again. Gives
 *  what goes there, false if the list has no entry behind. */
export function useListStep() {
  const router = useRouter()
  const index = useRouterState({ select: (s) => s.location.state.__TSR_index })
  // Of the same state as the index: what the page reads from the address follows a moment later.
  const isList = useRouterState({ select: (s) => !parseTasksSearch({ ...s.location.search }).ticket })
  const listAt = useRef<number>(undefined)
  useEffect(() => {
    if (isList) listAt.current = index
    // From before the list, a new step replaces it.
    else if (listAt.current !== undefined && index <= listAt.current) listAt.current = undefined
  }, [isList, index])
  return () => {
    const back = (listAt.current ?? Infinity) - router.history.location.state.__TSR_index
    if (back < 0) router.history.go(back)
    return back < 0
  }
}
