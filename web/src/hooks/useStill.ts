import { useEffect, useRef, useState, type FocusEvent, type PointerEvent } from 'react'

/** A pointer that was left on the list, or a focus, holds it no longer than this. */
export const STILL_MS = 30_000
/** The click of a tap comes after the finger or the pen has left. */
export const TAP_MS = 500

/** useStill says when the rows of a list must not move: while the pointer, a finger or the keyboard's
 *  focus is among them. A tap on a row that moved meanwhile would open nothing, or another one. */
export function useStill() {
  const [isStill, setStill] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const isPressed = useRef(false)

  const release = () => {
    clearTimeout(timer.current)
    isPressed.current = false
    setStill(false)
  }
  const hold = () => {
    clearTimeout(timer.current)
    timer.current = setTimeout(release, STILL_MS)
    setStill(true)
  }
  useEffect(() => () => clearTimeout(timer.current), [])

  const letGo = () => {
    clearTimeout(timer.current)
    timer.current = setTimeout(release, TAP_MS)
  }
  const byMouse = (event: PointerEvent) => event.pointerType !== 'touch' && hold()
  return {
    isStill,
    holds: {
      // A list can appear beneath an unmoving pointer as a page opens.
      onPointerMove: byMouse,
      onPointerDown: () => {
        isPressed.current = true
        hold()
      },
      onPointerCancel: release, // the finger scrolls
      onPointerLeave: (event: PointerEvent) => (event.pointerType === 'mouse' ? release() : letGo()),
      onKeyDownCapture: hold,
      // A click leaves the focus there too, and the user is elsewhere by then.
      onFocusCapture: (event: FocusEvent) => event.target.matches(':focus-visible') && hold(),
      // A press can take the focus away before its click. Safari gives it to no link or button.
      onBlurCapture: (event: FocusEvent) => !isPressed.current && !event.currentTarget.contains(event.relatedTarget) && release(),
    },
  }
}

/** What the arrows go through, in the order in which it is seen. */
export const itemsOf = (list: Element | null) => [...(list?.querySelectorAll<HTMLElement>('[data-item]') ?? [])]
