import { useCallback, useEffect, useRef, useState } from 'react'
import { getTickets, refreshTickets } from '@/api/client'
import type { TicketList } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** How soon the tickets are read again while the daemon is still asking Jira. */
export const REFRESHING_POLL_MS = 2000

/** The tickets the daemon knows. They are read again when `stamp` changes. */
export function useTickets(stamp: string) {
  const [list, setList] = useState<TicketList | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [asking, setAsking] = useState(false)
  // Answers may come out of order: only the latest question counts.
  const sent = useRef(0)

  const take = useCallback(async (read: () => Promise<TicketList>) => {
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
    void take(getTickets)
  }, [stamp, take])

  useEffect(() => {
    if (!list?.refreshing) return
    const timer = setTimeout(() => void take(getTickets), REFRESHING_POLL_MS)
    return () => clearTimeout(timer)
  }, [list, take])

  const tryAgain = async () => {
    setAsking(true)
    await take(refreshTickets)
    setAsking(false)
  }

  return { list, error, tryAgain, asking }
}
