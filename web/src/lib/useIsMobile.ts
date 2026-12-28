import { useEffect, useState } from 'react'
import { IN_PANE } from './workspace/pane'

// The canonical mobile breakpoint predicate. `md` (768px) is the Tailwind
// mobile/desktop threshold: `< md` (max-width: 767px) is the mobile surface.
// ONE predicate per app — `useCoarsePointer` composes on this; do not hand-roll
// a second size check. The shell's responsive CSS (`md:hidden` etc.) reads the
// same breakpoint; keep the two in sync (768px).
const MOBILE_MEDIA_QUERY = '(max-width: 767px)'

/**
 * True when the viewport is below the `md` breakpoint (< 768px). Subscribes to
 * viewport changes so a resized/orientation-changed window re-evaluates. Returns
 * `false` on environments without `matchMedia` (SSR / very old runtimes) so the
 * desktop layout stays the default.
 */
export function useIsMobile(): boolean {
  const [isMobile, setIsMobile] = useState<boolean>(() => readMobile())

  useEffect(() => {
    if (IN_PANE || typeof window === 'undefined' || !window.matchMedia) {
      return
    }
    const mql = window.matchMedia(MOBILE_MEDIA_QUERY)
    // Sync once on mount in case the initial lazy guess was wrong.
    setIsMobile(mql.matches)
    const onChange = (event: MediaQueryListEvent) => {
      setIsMobile(event.matches)
    }
    // addEventListener is the modern API; addListener is the deprecated Safari < 14 fallback.
    if (typeof mql.addEventListener === 'function') {
      mql.addEventListener('change', onChange)
      return () => mql.removeEventListener('change', onChange)
    }
    mql.addListener(onChange)
    return () => mql.removeListener(onChange)
  }, [])

  return isMobile
}

function readMobile(): boolean {
  // A narrow pane is in a window of a computer.
  if (IN_PANE) return false
  if (typeof window === 'undefined' || !window.matchMedia) {
    return false
  }
  return window.matchMedia(MOBILE_MEDIA_QUERY).matches
}
