import { useState, useEffect, useRef, useCallback } from 'react'
import { getHealthz } from '../api/client'
import type { Healthz } from '../api/types'
import { tellProjects } from '../lib/tasks/origins'

export type DaemonStatus = 'checking' | 'up' | 'down'

const POLL_INTERVAL_MS = 5000
const STALE_THRESHOLD_S = 15

export interface DaemonLivenessResult {
  status: DaemonStatus
  healthz: Healthz | null
  lastContactAgo: number | null
}

export function useDaemonLiveness(): DaemonLivenessResult {
  const [status, setStatus] = useState<DaemonStatus>('checking')
  const [healthz, setHealthz] = useState<Healthz | null>(null)
  const [lastContactAgo, setLastContactAgo] = useState<number | null>(null)

  // Local (monotonic-ish) timestamp of the last successful /healthz fetch. A
  // successful fetch means the daemon is reachable RIGHT NOW, so staleness is
  // measured against our own fetch clock — never against the server's wall
  // clock (which can be skewed relative to the browser and would otherwise
  // flip a healthy daemon to "down").
  const lastContactAtRef = useRef<number | null>(null)

  const check = useCallback(async () => {
    try {
      const data = await getHealthz()
      // Fetch succeeded ⇒ daemon is up. Stamp local contact time.
      lastContactAtRef.current = Date.now()
      // Before the pages about tickets go: what was typed there is put aside.
      // Without a login the answer says nothing of them.
      if (data.tasks === 'off') tellProjects([])
      setHealthz(data)
      setStatus('up')
      setLastContactAgo(0)
    } catch {
      // Fetch failed. The daemon is unreachable; report staleness measured
      // from the last successful local contact (or unknown if never reached).
      if (lastContactAtRef.current !== null) {
        const ageSec = (Date.now() - lastContactAtRef.current) / 1000
        setLastContactAgo(ageSec)
      } else {
        setLastContactAgo(null)
      }
      setStatus('down')
    }
  }, [])

  // Independently of the poll, demote to "down" once the last successful
  // contact is older than the stale threshold. This catches a poll that stops
  // succeeding (or never starts) without waiting on a server-supplied clock.
  const evaluateStaleness = useCallback(() => {
    if (lastContactAtRef.current === null) return
    const ageSec = (Date.now() - lastContactAtRef.current) / 1000
    if (ageSec > STALE_THRESHOLD_S) {
      setStatus('down')
      setLastContactAgo(ageSec)
    }
  }, [])

  useEffect(() => {
    check()
    const pollId = setInterval(check, POLL_INTERVAL_MS)
    const staleId = setInterval(evaluateStaleness, POLL_INTERVAL_MS)
    return () => {
      clearInterval(pollId)
      clearInterval(staleId)
    }
  }, [check, evaluateStaleness])

  return { status, healthz, lastContactAgo }
}
