import { useRouterState } from '@tanstack/react-router'
import type { HistoryState } from '@tanstack/history'

/** useOpens is how a row opens its session: the address remembers whether the list of a phone is the
 *  entry before it. The rows beside a session have that session before them. The open one adds no entry. */
export function useOpens() {
  const isHome = useRouterState({ select: (s) => s.location.pathname === '/' })
  return (isOpen: boolean) => (isOpen ? { replace: true, state: (was: HistoryState) => was } : { state: { fromList: isHome } })
}
