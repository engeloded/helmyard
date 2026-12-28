import { browserChoice } from './browserChoice'
import { useMediaQuery } from './useMediaQuery'
import { IN_PANE } from './workspace/pane'

/** The two ways to see the app. Both have the same pages and addresses. */
export type View = 'full' | 'simple'

/** The view of this browser, so that a phone and a desk can differ. */
export const viewChoice = browserChoice<View>('helmyard-view', 'full', (word) => word === 'full' || word === 'simple')

/** What the shell is made of: today's header and dock; the sessions in a sidebar; or, in the simple
 *  view of a phone, the sessions as its first page. */
export type Layout = 'full' | 'sidebar' | 'list'

/** The simple view needs room for the sidebar: a finger's rows take more of it than a mouse's. */
export function useLayout(): Layout {
  const view = viewChoice.use()
  const isTouch = useMediaQuery('(pointer: coarse)')
  const hasRoom = useMediaQuery(isTouch ? '(min-width: 1024px)' : '(min-width: 768px)')
  // A pane has no sidebar, so its page of sessions has them all.
  if (IN_PANE || view === 'full') return 'full'
  return hasRoom ? 'sidebar' : 'list'
}
