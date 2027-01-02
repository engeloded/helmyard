import { useEffect, useRef, useState, type FocusEvent, type PointerEvent } from 'react'

/** A pointer that was left on the list, or a focus, holds it no longer than this. */
export const STILL_MS = 30_000

/** useStill says when the rows of a list must not move: while the pointer or the keyboard's focus is
 *  among them. */
export function useStill() {
  const [isStill, setStill] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  const release = () => {
    clearTimeout(timer.current)
    setStill(false)
  }
  const hold = () => {
    clearTimeout(timer.current)
    timer.current = setTimeout(release, STILL_MS)
    setStill(true)
  }
  useEffect(() => () => clearTimeout(timer.current), [])

  const byMouse = (event: PointerEvent) => event.pointerType !== 'touch' && hold()
  return {
    isStill,
    holds: {
      // A list can appear beneath an unmoving pointer as a page opens.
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
