import { useSyncExternalStore } from 'react'

/** There is room for a panel beside the page's own column. */
const WIDE_SCREEN_QUERY = '(min-width: 1200px)'

const query = () => window.matchMedia?.(WIDE_SCREEN_QUERY)

function subscribe(onChange: () => void): () => void {
  const list = query()
  list?.addEventListener('change', onChange)
  return () => list?.removeEventListener('change', onChange)
}

export function useWideScreen(): boolean {
  return useSyncExternalStore(subscribe, () => query()?.matches ?? false)
}
