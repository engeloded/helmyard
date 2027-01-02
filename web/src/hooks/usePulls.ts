import { useCallback, useEffect, useRef, useState } from 'react'
import { getPulls, refreshPulls } from '@/api/client'
import type { PullList } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** How soon the list is read again while the daemon is still asking GitHub. */
export const REFRESHING_POLL_MS = 2000
/** And how often besides, while the page is looked at, so that its age and its checks move. */
export const PULLS_EVERY_MS = 60_000

/** The pull requests the daemon knows. They are read again when `stamp` changes. */
export function usePulls(stamp: string) {
  const [list, setList] = useState<PullList | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [asking, setAsking] = useState(false)
  // Answers may come out of order: only the latest question counts.
  const sent = useRef(0)

  const take = useCallback(async (read: () => Promise<PullList>) => {
    const mine = ++sent.current
    try {
      const answer = await read()
      if (mine !== sent.current) return
      setList(answer)
      setError(null)
    } catch (failure) {
      if (mine === sent.current) setError(errorMessage(failure))
    }
  }, [])

  useEffect(() => {
    void take(getPulls)
  }, [stamp, take])

  useEffect(() => {
    if (!list?.refreshing) return
    const timer = setTimeout(() => void take(getPulls), REFRESHING_POLL_MS)
    return () => clearTimeout(timer)
  }, [list, take])

  useEffect(() => {
    const timer = setInterval(() => {
      if (document.visibilityState !== 'hidden') void take(getPulls)
    }, PULLS_EVERY_MS)
    return () => clearInterval(timer)
  }, [take])

  const tryAgain = async () => {
    setAsking(true)
    await take(refreshPulls)
    setAsking(false)
  }

  return { list, error, tryAgain, asking, take }
}
