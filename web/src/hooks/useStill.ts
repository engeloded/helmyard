import { useEffect, useRef, useState, type FocusEvent, type PointerEvent } from 'react'

/** A pointer that was left on the list, or a focus, holds it no longer than this. */
export const STILL_MS = 30_000
/** The click of a tap comes this soon after the finger has left. */
export const TAP_MS = 500

/** useStill says when the rows of a list must not move: while the pointer or the keyboard's focus is
 *  among them, and from the touch of a finger to its click. A row that moved in between would lose the click,
 *  which the browser gives only to what is under the finger all the time. */
export function useStill() {
  const [isStill, setStill] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const isPressed = useRef(false)

  const release = () => {
    clearTimeout(timer.current)
    isPressed.current = false
    setStill(false)
  }
  const hold = (time = STILL_MS) => {
    clearTimeout(timer.current)
    timer.current = setTimeout(release, time)
    setStill(true)
  }
  useEffect(() => () => clearTimeout(timer.current), [])

  const byMouse = (event: PointerEvent) => event.pointerType !== 'touch' && hold()
  return {
    isStill,
    holds: {
      // A list can appear beneath an unmoving pointer as a page opens.
      onPointerMove: byMouse,
      onPointerDownCapture: () => {
        isPressed.current = true
        hold()
      },
      // A finger leaves as it is lifted, which is before the focus and the click of its tap.
      onPointerLeave: (event: PointerEvent) => (event.pointerType === 'touch' ? hold(TAP_MS) : release()),
      onKeyDownCapture: () => hold(),
      // A click leaves the focus there too, and the user is elsewhere by then.
      onFocusCapture: (event: FocusEvent) => event.target.matches(':focus-visible') && hold(),
      // A press can take the focus away before its click. Safari gives it to no link or button.
      onBlurCapture: (event: FocusEvent) => !isPressed.current && !event.currentTarget.contains(event.relatedTarget) && release(),
    },
  }
}

/** What the arrows go through, in the order in which it is seen. */
export const itemsOf = (list: Element | null) => [...(list?.querySelectorAll<HTMLElement>('[data-item]') ?? [])]
