import { useEffect, useState } from 'react'

/** What only a person does. A scroll or a focus of an element can be the page's own doing. */
const INPUT = ['pointerdown', 'keydown', 'wheel', 'touchstart', 'touchmove']

/**
 * usePresent says whether the user gave the page input within the last `minutes`; with 0 they are
 * always taken to be there. The opening of a session and a return to the page count as input.
 */
export function usePresent(minutes: number, open?: string): boolean {
  const [present, setPresent] = useState(true)

  useEffect(() => {
    if (minutes === 0) return
    const span = minutes * 60_000
    let last = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    let x: number | undefined
    let y: number | undefined
    const wait = (ms: number) => {
      timer = setTimeout(() => {
        const left = last + span - Date.now()
        if (left > 0) return wait(left)
        timer = undefined
        setPresent(false)
      }, ms)
    }
    const input = () => {
      last = Date.now()
      if (timer !== undefined) return
      setPresent(true)
      wait(span)
    }
    // A browser can tell of a pointer that rests while the page changes below it.
    const moved = (event: Event) => {
      const { screenX, screenY } = event as PointerEvent
      if (screenX !== x || screenY !== y) input()
      x = screenX
      y = screenY
    }
    const returned = () => document.visibilityState === 'visible' && input()
    // Of the window alone: that of an element does not reach a listener that does not capture.
    const focused = (event: Event) => event.target === event.currentTarget && input()

    // Captured, so that a terminal or a menu that keeps an event does not hide it.
    const how = { capture: true, passive: true }
    for (const type of INPUT) window.addEventListener(type, input, how)
    window.addEventListener('pointermove', moved, how)
    window.addEventListener('focus', focused)
    document.addEventListener('visibilitychange', returned)
    input()
    return () => {
      clearTimeout(timer)
      for (const type of INPUT) window.removeEventListener(type, input, how)
      window.removeEventListener('pointermove', moved, how)
      window.removeEventListener('focus', focused)
      document.removeEventListener('visibilitychange', returned)
    }
  }, [minutes, open])

  return minutes === 0 || present
}
