import { useCallback, useEffect, useRef, useState } from 'react'
import { errorMessage } from '@/lib/errorMessage'

/** How long an answer is waited for before it is asked for again. */
const GIVE_UP_MS = 60_000

export interface Polled<T> {
  data?: T
  error: string
  reload: () => void
  setData: (data: T) => void
}

/** usePolled reads something now, when `stamp` changes and every now and then, and not while the page
 *  is hidden or an answer is still on its way. What was read stays while it is read again, but never under another `owner`. */
export function usePolled<T>(owner: string, stamp: string, everyMs: number, load: () => Promise<T>): Polled<T> {
  const [read, setRead] = useState<{ owner: string; data?: T; error: string }>({ owner, error: '' })
  const loadRef = useRef(load)
  loadRef.current = load
  // Answers can come out of order, and only the last one asked for counts.
  const asked = useRef(0)
  const waitingSince = useRef<number>(undefined)
  const reload = useCallback(() => {
    const mine = ++asked.current
    waitingSince.current = Date.now()
    const settle = (next: Parameters<typeof setRead>[0]) => {
      if (mine !== asked.current) return
      waitingSince.current = undefined
      setRead(next)
    }
    loadRef.current().then(
      (data) => settle({ owner, data, error: '' }),
      (failure: unknown) => settle((last) => ({ owner, data: last.owner === owner ? last.data : undefined, error: errorMessage(failure) })),
    )
  }, [owner])

  const setData = useCallback((data: T) => {
    asked.current += 1
    waitingSince.current = undefined
    setRead({ owner, data, error: '' })
  }, [owner])

  useEffect(reload, [reload, stamp])
  useEffect(() => {
    const again = () => {
      const isWaiting = waitingSince.current !== undefined && Date.now() - waitingSince.current < GIVE_UP_MS
      if (!document.hidden && !isWaiting) reload()
    }
    const timer = setInterval(again, everyMs)
    document.addEventListener('visibilitychange', again)
    return () => {
      asked.current += 1
      clearInterval(timer)
      document.removeEventListener('visibilitychange', again)
    }
  }, [reload, everyMs])

  return read.owner === owner ? { data: read.data, error: read.error, reload, setData } : { error: '', reload, setData }
}
