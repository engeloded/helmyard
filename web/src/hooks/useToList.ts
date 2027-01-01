import { useRouter } from '@tanstack/react-router'
import { useSidebarLayout } from '@/lib/view'
import { IN_PANE } from '@/lib/workspace/pane'
import { leaveLayers, sharesHistory } from '@/lib/backLayers'
import { askCommand, isIdle } from '@/lib/workspace/ask'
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

/** Leaves the page of a session that the user has ended, if that page is still the one in view. Where it
 *  is in a pane that can close, the pane goes, and else the page leads to the list. */
export function useLeaveEnded() {
  const router = useRouter()
  const hasSidebar = useSidebarLayout()
  const toList = useToList(IN_PANE || hasSidebar ? '/' : '/sessions')
  return (id: string) => {
    // Read now, not at the last render: the user can have moved on while it ended.
    if (openSessionOf(router.state.location.pathname) !== id) return
    if (isIdle('close ended')) toList()
    else askCommand('close ended')
  }
}
