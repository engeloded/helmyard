import { useState, useEffect, useCallback, useMemo, useRef } from 'react'
import {
  getNotifications,
  dismissNotification,
  clearNotifications,
  createNotificationsWebSocket,
} from '../api/client'
import type { ServerStatus } from '../api/servers'
import { APIError, type Bell, type Wait } from '../api/types'
import { openBells } from '../lib/openBells'

// useNotifications is the in-app bell's data hook. It mirrors useSessionsDerived:
// a live WebSocket (the /api/notifications/ws topic) is the primary feed, with
// a polling fallback (GET /api/notifications) when the WS drops. The hook also
// exposes dismiss + clearAll actions that update the daemon's ring buffer AND
// optimistically update the local list so the UI feels instant.
//
// The "unread" count is purely client-side: it tracks how many events arrived
// via the live WS feed since the bell was last opened. When the bell opens,
// markRead() resets it. (Server-side, the ring buffer IS the shared history
// across tabs; the per-tab unread counter is the choice that avoids multi-tab
// divergence.)

const POLL_INTERVAL_MS = 30000
const WS_BACKOFF_INITIAL_MS = 1000
const WS_BACKOFF_MAX_MS = 30000
/** The highest id that this browser has seen in the open bell. */
const SEEN_KEY = 'sessionbay-bell-seen'

// A browser may refuse its storage: then what was seen is known only while the page is open.
function storedSeen(): number | null {
  try {
    const stored = localStorage.getItem(SEEN_KEY)
    const id = stored === null ? NaN : Number(stored)
    return Number.isFinite(id) ? id : null
  } catch {
    return null
  }
}

function storeSeen(id: number) {
  try {
    localStorage.setItem(SEEN_KEY, String(id))
  } catch {
    // See storedSeen.
  }
}

const highestOf = (bells: Bell[]) => bells.reduce((most, bell) => Math.max(most, bell.id), 0)

export interface NotificationsState {
  items: Bell[]
  unread: number
  loading: boolean
  error: string | null
  usingPoll: boolean
  /** Remove one notification from the daemon + the local list. What
   *  could not be dismissed comes back. */
  dismiss: (id: number) => Promise<void>
  /** Clear all notifications on the daemon + locally. Idempotent. */
  clearAll: () => Promise<void>
  /** Mark every currently-held notification as read (resets the badge). Called
   *  when the user opens the bell's sheet. */
  markRead: () => void
}

/** `waits` is what waits for the user now, null while that is not known. A question that was
 *  answered, wherever that was, is neither listed nor counted. `servers` say whose waits are among them. */
export function useNotifications(open: boolean, waits?: Wait[] | null, servers?: ServerStatus[], stamp?: string): NotificationsState {
  const [all, setItems] = useState<Bell[]>([])
  const [unreadIds, setUnreadIds] = useState<number[]>([])
  const items = useMemo(() => openBells(all, waits, servers?.filter((server) => server.listed).map((server) => server.key)), [all, waits, servers])
  // Null until this browser has a mark to count from.
  const [seen, setSeen] = useState(storedSeen)
  const see = useCallback((id: number) => {
    setSeen((last) => Math.max(last ?? 0, id))
    storeSeen(Math.max(storedSeen() ?? 0, id))
  }, [])
  const isMissed = (n: Bell) => n.asks === 'new_device' && seen !== null && n.id > seen
  const unread = items.filter((n) => !n.own && (unreadIds.includes(n.id) || isMissed(n))).length
  const hasMark = useRef(seen !== null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [usingPoll, setUsingPoll] = useState(false)

  const wsRef = useRef<WebSocket | null>(null)
  const backoffRef = useRef(WS_BACKOFF_INITIAL_MS)
  const reconnectTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pollTimerRef = useRef<ReturnType<typeof setInterval> | null>(null)
  const mountedRef = useRef(true)
  // Tracks the highest id we've already seen so a duplicate (a WS push that
  // races with a poll refresh) does not double-count toward the badge.
  const highestSeenRef = useRef(0)

  // What comes while the bell is open is read at once.
  const openRef = useRef(open)
  useEffect(() => {
    openRef.current = open
  }, [open])
  // What was dismissed here, which an answer that was on its way can still have.
  const goneRef = useRef({ ids: new Set<number>(), clears: new Set<{ upTo: number }>() })

  // addOne is the live WS feed callback: a single new event from the daemon's
  // notifier. It merges into the local list (newest-first) and
  // bumps the unread counter when the id is genuinely new.
  const addOne = useCallback((ev: Bell) => {
    if (!mountedRef.current) return
    setItems((prev) => {
      if (prev.some((n) => n.id === ev.id)) return prev
      const merged = [ev, ...prev].sort((a, b) => b.id - a.id)
      return merged
    })
    if (ev.id > highestSeenRef.current) {
      highestSeenRef.current = ev.id
      if (!openRef.current) setUnreadIds((ids) => [...ids, ev.id])
    }
  }, [])

  // poll is the polling-fallback reconciler. It REPLACES the local list with
  // the daemon's ring buffer (the source of truth) — it does NOT bump unread,
  // because a poll refresh is not a live edge (a notification the user has
  // already seen via the WS would otherwise re-increment the badge on every
  // reconnect). Only the live WS feed drives the badge.
  // The news of a new device is the exception: who was not there to get it live must still
  // see that it came. It counts while it is newer than what this browser saw in the open
  // bell. A browser without that mark takes what is there at its first poll as seen, its
  // own login included.
  const poll = useCallback(async () => {
    const before = highestSeenRef.current
    try {
      const res = await getNotifications()
      if (!mountedRef.current) return
      const gone = goneRef.current
      const there = res.items.filter((n) => !gone.ids.has(n.id) && ![...gone.clears].some((clear) => n.id <= clear.upTo))
      const newest = highestOf(res.items)
      // What came live while the answer was on its way must not get lost.
      setItems((prev) => [...prev.filter((n) => n.id > Math.max(before, newest)), ...there])
      if (!hasMark.current) {
        hasMark.current = true
        see(newest)
      }
      for (const n of res.items) {
        if (n.id > highestSeenRef.current) {
          highestSeenRef.current = n.id
        }
      }
      setError(null)
      setLoading(false)
    } catch (e) {
      if (!mountedRef.current) return
      setError(e instanceof Error ? e.message : 'Unknown error')
      setLoading(false)
    }
  }, [see])

  const startPolling = useCallback(() => {
    if (pollTimerRef.current) return
    setUsingPoll(true)
    void poll()
    pollTimerRef.current = setInterval(() => void poll(), POLL_INTERVAL_MS)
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

    const ws = createNotificationsWebSocket(
      (data) => {
        if (!mountedRef.current) return
        addOne(data)
        setError(null)
        backoffRef.current = WS_BACKOFF_INITIAL_MS
        stopPolling()
      },
      () => {
        if (!mountedRef.current) return
        startPolling()
      },
    )

    // The live feed brings nothing of what was before it, the first time and after each gap.
    ws.onopen = () => void poll()

    ws.onclose = () => {
      if (!mountedRef.current) return
      startPolling()
      const delay = backoffRef.current
      backoffRef.current = Math.min(backoffRef.current * 2, WS_BACKOFF_MAX_MS)
      reconnectTimerRef.current = setTimeout(() => {
        stopPolling()
        connectWS()
      }, delay)
    }

    wsRef.current = ws
  }, [addOne, poll, startPolling, stopPolling])

  useEffect(() => {
    mountedRef.current = true
    connectWS()
    void poll()

    return () => {
      mountedRef.current = false
      if (wsRef.current) {
        wsRef.current.onclose = null
        wsRef.current.onerror = null
        wsRef.current.onopen = null
        wsRef.current.close()
      }
      if (reconnectTimerRef.current) clearTimeout(reconnectTimerRef.current)
      if (pollTimerRef.current) clearInterval(pollTimerRef.current)
    }
  }, [connectWS, poll])

  useEffect(() => {
    if (!open || all.length === 0) return
    hasMark.current = true
    see(highestOf(all))
  }, [open, all, see])

  // The daemon takes down the bell of a pull request that was repaired or merged. The feed only
  // adds, so the list is read again when the pull requests have changed.
  const seenStamp = useRef(stamp)
  useEffect(() => {
    if (seenStamp.current === stamp) return
    seenStamp.current = stamp
    void poll()
  }, [stamp, poll])

  // When the bell opens: mark every currently-held item as read (badge → 0)
  // + reconcile the history with a fresh poll (so a bell opened after the WS
  // dropped has the freshest data). Re-render only when needed.
  useEffect(() => {
    if (open) {
      setUnreadIds([])
      void poll()
    }
  }, [open, poll])

  const dismiss = useCallback(async (id: number) => {
    // Optimistic: remove locally first, then call the daemon. On an error a poll
    // brings back what the daemon still has: its ring buffer is the source of truth.
    setItems((prev) => prev.filter((n) => n.id !== id))
    goneRef.current.ids.add(id)
    try {
      await dismissNotification(id)
    } catch (e) {
      if (e instanceof APIError && e.status === 404) return // it was dismissed elsewhere
      goneRef.current.ids.delete(id)
      void poll()
    }
  }, [poll])

  const clearAll = useCallback(async () => {
    setItems([])
    // One of its own for each, so that one that fails takes nothing back that another did.
    const clear = { upTo: highestSeenRef.current }
    goneRef.current.clears.add(clear)
    try {
      await clearNotifications()
    } catch {
      goneRef.current.clears.delete(clear)
      void poll()
    }
  }, [poll])

  const markRead = useCallback(() => {
    setUnreadIds([])
  }, [])

  return {
    items,
    unread,
    loading,
    error,
    usingPoll,
    dismiss,
    clearAll,
    markRead,
  }
}
