import { useSyncExternalStore } from 'react'

/** A phone held sideways: it has no height to spare for anything beside the terminal. */
const SHORT_TOUCH_SCREEN_QUERY = '(max-height: 500px) and (pointer: coarse)'

const query = () => window.matchMedia?.(SHORT_TOUCH_SCREEN_QUERY)

function subscribe(onChange: () => void): () => void {
  const list = query()
  list?.addEventListener('change', onChange)
  return () => list?.removeEventListener('change', onChange)
}

export function useShortTouchScreen(): boolean {
  return useSyncExternalStore(subscribe, () => query()?.matches ?? false)
}
