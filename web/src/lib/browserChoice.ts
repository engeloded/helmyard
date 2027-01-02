import { useSyncExternalStore } from 'react'

/** browserChoice keeps a word in this browser, as light and dark mode are kept. One that `isKnown`
 *  refuses counts as none. A browser without storage keeps it for as long as the page is open. */
export function browserChoice<T extends string>(key: string, fallback: T, isKnown: (word: string) => boolean) {
  const listeners = new Set<() => void>()
  let now: T | undefined

  const read = (): T => {
    try {
      const kept = window.localStorage.getItem(key)
      return kept !== null && isKnown(kept) ? (kept as T) : fallback
    } catch {
      return fallback
    }
  }
  const tell = () => listeners.forEach((listener) => listener())
  const get = () => (now ??= read())
  const set = (value: T) => {
    now = value
    try {
      window.localStorage.setItem(key, value)
    } catch {
      // It holds for this page then.
    }
    tell()
  }
  const subscribe = (listener: () => void) => {
    listeners.add(listener)
    return () => void listeners.delete(listener)
  }
  /** Reads it anew. */
  const recall = () => {
    now = undefined
    tell()
  }
  return { get, set, recall, use: () => useSyncExternalStore(subscribe, get) }
}
