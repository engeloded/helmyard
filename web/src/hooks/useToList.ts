import { useRouter } from '@tanstack/react-router'
import { useSidebarLayout } from '@/lib/view'
import { leaveLayers, sharesHistory } from '@/lib/backLayers'
import { closeEnded } from '@/lib/workspace/ask'
import { openSessionOf } from './useOpenSession'

/** Leads from a session to the list of them. */
export function useToList(to: '/' | '/sessions' = '/sessions') {
  const router = useRouter()
  return () => {
    // Where the list is the screen before, this is a step back, so that no visit adds two.
    if (router.history.location.state.fromList && !sharesHistory()) leaveLayers(() => router.history.back())
    else void router.navigate({ to, replace: true })
  }
}

/** After the user has ended a session: the panes that show it close. A page without panes goes to the list,
 *  if it is still the one in view. */
export function useLeaveEnded() {
  const router = useRouter()
  const hasSidebar = useSidebarLayout()
  const toList = useToList(hasSidebar ? '/' : '/sessions')
  return (id: string) => {
    // Read now, not at the last render: the user can have moved on while it ended.
    if (!closeEnded(id) && openSessionOf(router.state.location.pathname) === id) toList()
  }
}
