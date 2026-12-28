import { useEffect, useState } from 'react'
import { isTypedIn, onTyping } from './workspace/frames'
import { IN_PANE } from './workspace/pane'

/** What an on-screen keyboard may not cover while it types there. */
export const TYPED_INTO = '[data-terminal],[data-chat-box]'

/** What hides less than this is browser chrome, not an on-screen keyboard. */
const MIN_KEYBOARD_HEIGHT_PX = 120

/** What the viewport shows of the page. A zoom shrinks the visual viewport too, by exactly its scale. */
const visibleHeight = (viewport: VisualViewport) => viewport.height * viewport.scale
const isKeyboardOpen = (viewport: VisualViewport, page = document) => page.documentElement.clientHeight - visibleHeight(viewport) >= MIN_KEYBOARD_HEIGHT_PX

/** Closes the on-screen keyboard that types into an element inside `owner`. With an attached
 *  keyboard there is none, and the user goes on typing. */
export function closeKeyboard(owner: string): void {
  const typing = document.activeElement
  // The viewport of a frame is the frame itself, whatever covers it.
  const page = IN_PANE ? window.parent : window
  if (!page.visualViewport || !isKeyboardOpen(page.visualViewport, page.document)) return
  if (typing instanceof HTMLElement && typing.closest(owner)) typing.blur()
}

/** The height above the on-screen keyboard while it types into an element inside `owner` (a
 *  selector) or into a pane's, or null. A keyboard opened for anything else leaves the layout alone: the browser
 *  shows that input by itself. The keyboard covers the page without resizing it, so only the
 *  visual viewport tells. */
export function useHeightAboveKeyboard(owner: string): number | null {
  const [height, setHeight] = useState<number | null>(null)

  useEffect(() => {
    const viewport = window.visualViewport
    if (!viewport) return
    const measure = () => {
      const layout = document.documentElement.clientHeight
      const owned = Boolean(document.activeElement?.closest(owner)) || isTypedIn(document.activeElement)
      // iOS pans the page up to the input. Zoomed in, the offset is where the user looks instead.
      const panned = viewport.scale > 1 ? 0 : viewport.offsetTop
      setHeight(isKeyboardOpen(viewport) && owned ? Math.round(Math.min(layout, visibleHeight(viewport) + panned)) : null)
    }
    // Between a focusout and the focusin after it nothing has the focus, so look once both are done.
    let settled: number | undefined
    const measureSettled = () => {
      window.clearTimeout(settled)
      settled = window.setTimeout(measure)
    }
    measure()
    const stopHearing = onTyping(measureSettled)
    viewport.addEventListener('resize', measure)
    viewport.addEventListener('scroll', measure)
    document.addEventListener('focusin', measureSettled)
    document.addEventListener('focusout', measureSettled)
    return () => {
      window.clearTimeout(settled)
      stopHearing()
      viewport.removeEventListener('resize', measure)
      viewport.removeEventListener('scroll', measure)
      document.removeEventListener('focusin', measureSettled)
      document.removeEventListener('focusout', measureSettled)
    }
  }, [owner])

  return height
}
