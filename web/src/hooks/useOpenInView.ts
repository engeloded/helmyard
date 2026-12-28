import { useEffect, useRef, type RefObject } from 'react'
import { itemsOf } from './useStill'

/** useOpenInView brings the row of the session that is open into view: the palette, an alert or a reload
 *  can open one whose row is out of sight. `keys` are the items that show. It does so once the row is
 *  there, and again until the list `isWhole`, since what comes in above pushes the row away. From then
 *  on the list is the user's to scroll. */
export function useOpenInView(list: RefObject<HTMLElement | null>, keys: string[], open: string | undefined, isWhole: boolean) {
  const done = useRef<string>(undefined)
  const isThere = open !== undefined && keys.includes(open)
  useEffect(() => {
    if (!open) done.current = undefined
    if (!isThere || done.current === open) return
    itemsOf(list.current).find((item) => item.dataset.item === open)?.scrollIntoView?.({ block: 'nearest' })
    if (isWhole) done.current = open
  }, [list, open, isThere, isWhole])
}
