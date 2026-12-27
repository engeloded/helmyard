import { useEffect, useRef, useState, type FocusEvent, type PointerEvent, type RefObject } from 'react'

/** A pointer that was left on the list, or a focus, holds it no longer than this. */
export const STILL_MS = 30_000

/** useStill says when the rows of a list must not move: while the pointer or the keyboard's focus is
 *  among them. */
export function useStill(list: RefObject<HTMLElement | null>) {
  const [isStill, setStill] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  /** A row that moves loses the focus, so it gets it again. */
  const focused = useRef<string>(undefined)

  const release = () => {
    clearTimeout(timer.current)
    setStill(false)
  }
  const hold = () => {
    clearTimeout(timer.current)
    timer.current = setTimeout(() => {
      const at = document.activeElement
      focused.current = at instanceof HTMLElement && list.current?.contains(at) ? at.dataset.item : undefined
      release()
    }, STILL_MS)
    setStill(true)
  }
  useEffect(() => () => clearTimeout(timer.current), [])
  useEffect(() => {
    const name = focused.current
    if (isStill || !name) return
    focused.current = undefined
    if (list.current?.contains(document.activeElement)) return
    itemsOf(list.current).find((item) => item.dataset.item === name)?.focus()
  }, [isStill, list])

  const byMouse = (event: PointerEvent) => event.pointerType !== 'touch' && hold()
  return {
    isStill,
    holds: {
      onPointerEnter: byMouse,
      onPointerMove: byMouse,
      onPointerLeave: release,
      onKeyDownCapture: hold,
      // A click leaves the focus there too, and the user is elsewhere by then.
      onFocusCapture: (event: FocusEvent) => event.target.matches(':focus-visible') && hold(),
      onBlurCapture: (event: FocusEvent) => !event.currentTarget.contains(event.relatedTarget) && release(),
    },
  }
}

/** What the arrows go through, in the order in which it is seen. */
export const itemsOf = (list: Element | null) => [...(list?.querySelectorAll<HTMLElement>('[data-item]') ?? [])]
