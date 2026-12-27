import { useState, useEffect, useCallback, useRef } from 'react'
import { getSnapshot, createWebSocket } from '../api/client'
import type { Snapshot } from '../api/types'

const POLL_INTERVAL_MS = 10000
const WS_BACKOFF_INITIAL_MS = 1000
const WS_BACKOFF_MAX_MS = 30000

export interface DerivedState {
  snapshot: Snapshot | null
  loading: boolean
  error: string | null
  usingPoll: boolean
  /** How often the live connection came back after it was lost, as when the daemon restarts. */
  reconnects: number
}

export function useSessionsDerived(): DerivedState {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [usingPoll, setUsingPoll] = useState(false)
  const [reconnects, setReconnects] = useState(0)

  const wsRef = useRef<WebSocket | null>(null)
  const backoffRef = useRef(WS_BACKOFF_INITIAL_MS)
  const reconnectTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pollTimerRef = useRef<ReturnType<typeof setInterval> | null>(null)
  const mountedRef = useRef(true)
  const lostRef = useRef(false)

  // Answers may come out of order: only a poll sent after what is shown counts.
  const sentRef = useRef(0)
  const shownRef = useRef(0)

  const poll = useCallback(async () => {
    const sent = ++sentRef.current
    try {
      const data = await getSnapshot()
      if (!mountedRef.current || sent < shownRef.current) return
      shownRef.current = sent
      setSnapshot(data)
      setError(null)
      setLoading(false)
    } catch (e) {
      if (!mountedRef.current) return
      setError(e instanceof Error ? e.message : 'Unknown error')
      setLoading(false)
    }
  }, [])

  const startPolling = useCallback(() => {
    if (pollTimerRef.current) return
    setUsingPoll(true)
    poll()
    pollTimerRef.current = setInterval(poll, POLL_INTERVAL_MS)
  }, [poll])

  const stopPolling = useCallback(() => {
    if (pollTimerRef.current) {
      clearInterval(pollTimerRef.current)
      pollTimerRef.current = null
    }
    setUsingPoll(false)
  }, [])

  const connectWS = useCallback(() => {
    if (!mountedRef.current) return

    const ws = createWebSocket(
      (data) => {
        if (!mountedRef.current) return
        shownRef.current = sentRef.current + 1
        setSnapshot(data)
        setError(null)
        setLoading(false)
        backoffRef.current = WS_BACKOFF_INITIAL_MS
        stopPolling()
      },
      () => {
        // WS error — fall back to polling
        if (!mountedRef.current) return
        startPolling()
      }
    )

    ws.onopen = () => {
      if (!mountedRef.current || !lostRef.current) return
      lostRef.current = false
      setReconnects((n) => n + 1)
    }

    ws.onclose = () => {
      if (!mountedRef.current) return
      lostRef.current = true
      startPolling()
      const delay = backoffRef.current
      backoffRef.current = Math.min(backoffRef.current * 2, WS_BACKOFF_MAX_MS)
      reconnectTimerRef.current = setTimeout(() => {
        stopPolling()
        connectWS()
      }, delay)
    }

    wsRef.current = ws
  }, [startPolling, stopPolling])

  useEffect(() => {
    mountedRef.current = true
    connectWS()

    return () => {
      mountedRef.current = false
      if (wsRef.current) {
        wsRef.current.onclose = null
        wsRef.current.close()
      }
      if (reconnectTimerRef.current) clearTimeout(reconnectTimerRef.current)
      if (pollTimerRef.current) clearInterval(pollTimerRef.current)
    }
  }, [connectWS])

  return { snapshot, loading, error, usingPoll, reconnects }
}
