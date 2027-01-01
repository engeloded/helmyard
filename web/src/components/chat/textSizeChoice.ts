import { useSyncExternalStore } from 'react'

const STORAGE_KEY = 'sessionbay-chat-text-size'
/** In percent. */
export const CHAT_TEXT_SIZES = [100, 115, 130] as const

const listeners = new Set<() => void>()
let size = 100

function apply(next: number) {
  size = next
  document.documentElement.style.setProperty('--chat-text-size', String(next / 100))
  listeners.forEach((listener) => listener())
}

/** Takes the size that this browser had last. */
export function recallChatTextSize() {
  const kept = Number(window.localStorage.getItem(STORAGE_KEY))
  apply(CHAT_TEXT_SIZES.find((s) => s === kept) ?? 100)
}

/** useChatTextSize is the size of the text in Chat, and what changes it to the next one. */
export function useChatTextSize() {
  const now = useSyncExternalStore((listener) => {
    listeners.add(listener)
    return () => void listeners.delete(listener)
  }, () => size)
  const next = CHAT_TEXT_SIZES.find((s) => s > now) ?? CHAT_TEXT_SIZES[0]
  const change = () => {
    window.localStorage.setItem(STORAGE_KEY, String(next))
    apply(next)
  }
  return { size: now, next, change }
}
