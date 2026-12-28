import { useIsMobile } from '@/lib/useIsMobile'
import { useShortTouchScreen } from '@/lib/useShortTouchScreen'
import { IN_PANE } from './pane'

/** Whether there are tabs and panes here: not on a phone, whichever way it is held, nor in a window that
 *  is as narrow. A pane is in a window that has them, however narrow it is itself. */
export function useCanSplit(): boolean {
  const isNarrow = useIsMobile()
  const isShort = useShortTouchScreen()
  return IN_PANE || (!isNarrow && !isShort)
}
