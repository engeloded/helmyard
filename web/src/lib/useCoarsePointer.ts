import { useEffect, useState } from 'react'
import { useIsMobile } from './useIsMobile'

// The canonical "adapted mode" predicate. A touch device is one where EITHER the
// viewport is mobile-sized (`useIsMobile`, the size predicate) OR the primary
// pointer is coarse (a finger/stylus on a tablet or a touch-first laptop at any
// width). The terminal adapted mode renders IFF this returns true; the desktop
// toolbar stays otherwise. Composed on `useIsMobile` — one canonical size
// predicate.
const COARSE_POINTER_QUERY = '(pointer: coarse)'

/**
 * True when the surface should render its touch "adapted mode": a mobile-width
 * viewport OR a coarse primary pointer. Subscribes to pointer changes. Returns
 * `false` when the environment lacks `matchMedia` (desktop stays the default).
 */
export function useCoarsePointer(): boolean {
  const isMobile = useIsMobile()
  const [hasCoarsePointer, setHasCoarsePointer] = useState<boolean>(() =>
    readCoarsePointer(),
  )

  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) {
      return
    }
    const mql = window.matchMedia(COARSE_POINTER_QUERY)
    setHasCoarsePointer(mql.matches)
    const onChange = (event: MediaQueryListEvent) => {
      setHasCoarsePointer(event.matches)
    }
    if (typeof mql.addEventListener === 'function') {
      mql.addEventListener('change', onChange)
      return () => mql.removeEventListener('change', onChange)
    }
    mql.addListener(onChange)
    return () => mql.removeListener(onChange)
  }, [])

  return isMobile || hasCoarsePointer
}

function readCoarsePointer(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) {
    return false
  }
  return window.matchMedia(COARSE_POINTER_QUERY).matches
}
