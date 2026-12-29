import { useMediaQuery } from './useMediaQuery'
import { IN_PANE } from './workspace/pane'

/** When the window has room to keep its session list beside a page. */
export function useSidebarLayout(): boolean {
  const isTouch = useMediaQuery('(pointer: coarse)')
  const hasRoom = useMediaQuery(isTouch ? '(min-width: 1024px)' : '(min-width: 768px)')
  return !IN_PANE && hasRoom
}
