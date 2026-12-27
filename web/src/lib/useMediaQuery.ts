import { useCallback, useSyncExternalStore } from 'react'

/** Whether a media query holds now; false where there are none. */
export function useMediaQuery(query: string): boolean {
  const subscribe = useCallback(
    (changed: () => void) => {
      const media = window.matchMedia?.(query)
      media?.addEventListener?.('change', changed)
      return () => media?.removeEventListener?.('change', changed)
    },
    [query],
  )
  return useSyncExternalStore(subscribe, () => window.matchMedia?.(query)?.matches ?? false)
}
