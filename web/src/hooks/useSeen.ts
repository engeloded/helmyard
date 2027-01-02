import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { markSeen } from '@/api/seen'
import type { ServerStatus } from '@/api/servers'
import { APIError, type Snapshot } from '@/api/types'
import { serverOf, splitRef } from '@/lib/serverRef'
import { isQuestion, waitFor } from '@/lib/sessionState'
import { useOpenSession } from './useOpenSession'
import { usePresent } from './usePresent'

/** How long before a key goes again: after the network lost it, or while its wait is still listed. */
const RETRY_MS = 5_000

const followVisibility = (changed: () => void) => {
  document.addEventListener('visibilitychange', changed)
  return () => document.removeEventListener('visibilitychange', changed)
}
/** A window without the focus counts: it is looked at. */
const useVisible = () => useSyncExternalStore(followVisibility, () => document.visibilityState === 'visible')

/** Closes the pop-ups that this device still shows of a session. */
async function closePopUps(ref: string) {
  try {
    const registration = await navigator.serviceWorker?.getRegistration()
    for (const shown of (await registration?.getNotifications({ tag: ref })) ?? []) shown.close()
  } catch {
    // Without a service worker there are none.
  }
}

/** Without what has been seen, the same object when that changes nothing. */
function without(snapshot: Snapshot, seen: ReadonlySet<string>): Snapshot {
  const gone = snapshot.needs_you.filter((wait) => seen.has(wait.key))
  if (gone.length === 0) return snapshot
  const rested = new Set(gone.map((wait) => wait.ledger_id))
  return {
    ...snapshot,
    needs_you: snapshot.needs_you.filter((wait) => !seen.has(wait.key)),
    sessions: snapshot.sessions.map((s) => (rested.has(s.id) && s.activity === 'finished' ? { ...s, activity: 'idle' } : s)),
  }
}

/** Without the finished turns of sessions that still run: they show as running. Their alerts have
 *  gone, and the turn is news once nothing runs, unless it was seen. */
function withoutRunning(snapshot: Snapshot): Snapshot {
  const running = new Set(snapshot.sessions.filter((s) => s.activity === 'working').map((s) => s.id))
  const shown = snapshot.needs_you.filter((wait) => wait.asks !== 'message' || !wait.ledger_id || !running.has(wait.ledger_id))
  return shown.length === snapshot.needs_you.length ? snapshot : { ...snapshot, needs_you: shown }
}

/**
 * useSeen takes a finished turn out of the list once the user looks at the page of its session, and
 * tells the session's server, so that other devices agree. It gives the list that all pages get.
 * A visible page is looked at where it had input within the last `minutes`, or always with 0.
 */
export function useSeen(snapshot: Snapshot | null, servers?: ServerStatus[], minutes = 5): Snapshot | null {
  const open = useOpenSession()
  const visible = useVisible()
  const present = usePresent(minutes, open)
  const looking = visible && present
  const [seen, setSeen] = useState<ReadonlySet<string>>(new Set())
  const openWait = open ? waitFor(snapshot, open) : undefined
  const idleEnd = snapshot?.sessions.find((session) => session.id === open)?.seen_end_key
  // A read turn put back in Finished stays there while its page is already open.
  const [readHere, setReadHere] = useState<{ ref: string; key: string }>()
  const alreadyOpen = readHere?.ref === open ? readHere : undefined
  if (open && idleEnd && idleEnd !== alreadyOpen?.key) setReadHere({ ref: open, key: idleEnd })
  else if (readHere && !alreadyOpen) setReadHere(undefined)
  const putBack = !!alreadyOpen && openWait?.turn_key === alreadyOpen.key
  // In the same render, so that a turn that ends while the page is open never shows as finished.
  if (looking && openWait?.asks === 'message' && !putBack && !seen.has(openWait.key)) setSeen(new Set([...seen, openWait.key]))
  // A key that the server no longer lists is of no more use.
  if (snapshot && seen.size > 0) {
    const listed = new Set(snapshot.needs_you.map((wait) => wait.key))
    const kept = [...seen].filter((key) => listed.has(key))
    if (kept.length < seen.size) setSeen(new Set(kept))
  }

  /** When each key may be asked for again; never, once it was refused. */
  const asked = useRef(new Map<string, number>())
  /** Keys that could not be sent while their server was away: they go only from the open page. */
  const held = useRef(new Set<string>())
  useEffect(() => {
    // A wait that left the list and comes back is new to the server: it read the end of the turn again.
    const listed = new Set(snapshot?.needs_you.map((wait) => wait.key))
    for (const key of asked.current.keys()) if (!listed.has(key)) asked.current.delete(key)
    for (const wait of snapshot?.needs_you ?? []) {
      const ref = wait.ledger_id
      if (!ref || !seen.has(wait.key) || Date.now() < (asked.current.get(wait.key) ?? 0)) continue
      // An older server says nothing of how its sessions stand, and has no route for this.
      if (!snapshot?.sessions.some((s) => s.id === ref && s.activity)) continue
      const server = serverOf(ref)
      if (server && servers?.find(({ key }) => key === server)?.state !== 'online') {
        held.current.add(wait.key)
        continue
      }
      if (held.current.has(wait.key) && open !== ref) continue
      asked.current.set(wait.key, Infinity)
      const again = () => {
        if (asked.current.has(wait.key)) asked.current.set(wait.key, Date.now() + RETRY_MS)
      }
      markSeen(ref, splitRef(wait.key).id).then(again, (error: unknown) => {
        const refused = error instanceof APIError && (error.status === 403 || error.status === 404)
        if (!refused) again()
      })
    }
  }, [snapshot, servers, seen, open])

  const asking = isQuestion(openWait)
  const waitKey = openWait?.key
  useEffect(() => {
    if (open && looking && !asking) void closePopUps(open)
  }, [open, looking, asking, waitKey])

  return useMemo(() => snapshot && withoutRunning(without(snapshot, seen)), [snapshot, seen])
}
