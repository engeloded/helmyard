// The mode of "Auto": that of the clock, but what the user chose by the quick toggle holds until the next
// switch. It changes by a timer and when the page shows again, and never under a message that is being typed.
import { useCallback, useEffect, useState } from 'react'
import { modeByClock, nextSwitch, type Mode } from '@/lib/dayNight'

/** How long a switch waits at most for the user to leave the message box. */
const WAIT_MS = 3 * 60_000

interface Hold {
  mode: Mode
  until: number
}

function readHold(key: string): Hold | undefined {
  try {
    const hold = JSON.parse(localStorage.getItem(key) ?? 'null') as Hold | null
    return hold && hold.until > Date.now() && (hold.mode === 'light' || hold.mode === 'dark') ? hold : undefined
  } catch {
    return undefined
  }
}

const due = (key: string) => readHold(key)?.mode ?? modeByClock(new Date())

const isTyping = () => !!document.activeElement?.matches('[data-chat-box] :is(textarea, [contenteditable="true"])')

export function useClockMode(isAuto: boolean, key: string) {
  const [shown, setShown] = useState<Mode>(() => due(key))

  useEffect(() => {
    if (!isAuto) return
    let timer: number | undefined
    let limit: number | undefined
    const stopWaiting = () => {
      window.clearTimeout(limit)
      limit = undefined
      document.removeEventListener('focusout', left)
    }
    const take = () => {
      stopWaiting()
      setShown(due(key))
    }
    // The focus has only moved once the event is over.
    const left = () => window.setTimeout(() => !isTyping() && take(), 0)
    const look = () => {
      window.clearTimeout(timer)
      const now = new Date()
      const until = Math.min(nextSwitch(now).getTime(), readHold(key)?.until ?? Infinity)
      timer = window.setTimeout(look, until - now.getTime() + 500)
      if (!isTyping()) return take()
      if (limit !== undefined) return
      limit = window.setTimeout(take, WAIT_MS)
      document.addEventListener('focusout', left)
    }
    const onStorage = (event: StorageEvent) => event.key === key && take()
    look()
    document.addEventListener('visibilitychange', look)
    window.addEventListener('storage', onStorage)
    return () => {
      window.clearTimeout(timer)
      stopWaiting()
      document.removeEventListener('visibilitychange', look)
      window.removeEventListener('storage', onStorage)
    }
  }, [isAuto, key])

  const hold = useCallback(
    (mode: Mode) => {
      localStorage.setItem(key, JSON.stringify({ mode, until: nextSwitch(new Date()).getTime() }))
      setShown(mode)
    },
    [key],
  )
  /** Forgets what was held, as when Auto is chosen anew. */
  const restart = useCallback(() => {
    localStorage.removeItem(key)
    setShown(modeByClock(new Date()))
  }, [key])

  return { mode: shown, hold, restart }
}
