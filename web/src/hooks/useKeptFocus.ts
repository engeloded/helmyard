import { useLayoutEffect, useRef, type FocusEvent, type RefObject } from 'react'
import { itemsOf } from './useStill'

/** useKeptFocus gives the focus back to a row that moves. In another group it is another element, and
 *  without this the keys would begin at the top of the page again. */
export function useKeptFocus(list: RefObject<HTMLElement | null>) {
  const at = useRef<string>(undefined)
  useLayoutEffect(() => {
    if (at.current === undefined || document.activeElement !== document.body) return
    const items = itemsOf(list.current)
    // The row can be gone altogether. Then it is where Tab comes in.
    ;(items.find((item) => item.dataset.item === at.current) ?? items.find((item) => item.tabIndex === 0))?.focus()
  })
  return {
    onFocus: (event: FocusEvent<HTMLElement>) => {
      const row = event.target.closest('[data-row]')
      const item = event.target.closest<HTMLElement>('[data-item]') ?? row?.querySelector<HTMLElement>('[data-item]')
      if (item) at.current = item.dataset.item
    },
    // React tells of no blur when it takes the row away itself. The menu of a row belongs to it.
    onBlur: (event: FocusEvent<HTMLElement>) => {
      const to = event.relatedTarget
      if (!event.currentTarget.contains(to) && !to?.closest('[role="menu"]')) at.current = undefined
    },
  }
}
