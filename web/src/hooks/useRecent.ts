import { useEffect, useMemo, useRef, useState } from 'react'
import { getHistory } from '@/api/client'
import type { ServerStatus } from '@/api/servers'
import type { PastSession, Snapshot } from '@/api/types'
import { onlyServer } from '@/lib/serverRef'
import { homeStamp } from './useHome'

const EVERY_MS = 20_000
/** How long an answer is waited for before it is asked for again. */
const GIVE_UP_MS = 60_000
const RECENT = 6
const NONE: PastSession[] = []

const endedAt = (session: PastSession) => Date.parse(session.end?.at ?? session.updated_at)

/** What is asked of one server. */
interface Asking {
  stamp: string
  /** When the answer that is awaited was asked for. */
  since?: number
  /** Something changed meanwhile. */
  again?: boolean
}

/** useRecent is the work that ended last, here and on the servers that can be asked, or of `only` one of
 *  them. Each server is asked for itself: one that is slow or fails holds up no other, and what it said
 *  before stays while it is connected. */
export function useRecent(own: PastSession[] = NONE, servers: ServerStatus[], only: string | null, snapshot: Snapshot | null, changes: number): PastSession[] {
  const [lists, setLists] = useState<Record<string, PastSession[]>>({})
  const asking = useRef(new Map<string, Asking>())
  const online = servers.filter(({ state, update }) => state === 'online' && !update).map(({ key }) => key).join(' ')
  const keys = useMemo(() => online.split(' ').filter((key) => key && (only === null || only === key)), [online, only])

  const read = useRef((key: string) => {
    const mine = asking.current.get(key)
    if (!mine) return
    if (mine.since !== undefined && Date.now() - mine.since < GIVE_UP_MS) {
      mine.again = true
      return
    }
    const since = Date.now()
    asking.current.set(key, { stamp: mine.stamp, since })
    const isCurrent = () => asking.current.get(key)?.since === since
    const settle = () => {
      const { stamp, again } = asking.current.get(key)!
      asking.current.set(key, { stamp })
      if (again) read.current(key)
    }
    getHistory({ state: 'dead', order: 'changed', page: 1, limit: RECENT }, key).then(
      ({ items }) => {
        if (!isCurrent()) return
        setLists((last) => ({ ...last, [key]: items }))
        settle()
      },
      () => isCurrent() && settle(), // what it said before stays, and it is asked again soon
    )
  })

  useEffect(() => {
    for (const key of asking.current.keys()) if (!keys.includes(key)) asking.current.delete(key)
    for (const key of keys) {
      const stamp = `${snapshot ? homeStamp(onlyServer(snapshot, key)) : ''} ${changes}`
      const last = asking.current.get(key)
      if (last?.stamp === stamp) continue
      asking.current.set(key, { ...last, stamp })
      read.current(key)
    }
  }, [keys, snapshot, changes])

  useEffect(() => {
    if (keys.length === 0) return
    const again = () => {
      if (!document.hidden) for (const key of keys) if (asking.current.get(key)?.since === undefined || Date.now() - asking.current.get(key)!.since! >= GIVE_UP_MS) read.current(key)
    }
    const timer = setInterval(again, EVERY_MS)
    document.addEventListener('visibilitychange', again)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', again)
    }
  }, [keys])
  useEffect(() => {
    const all = asking.current
    return () => all.clear()
  }, [])

  return useMemo(() => [...(only ? NONE : own), ...keys.flatMap((key) => lists[key] ?? NONE)].sort((a, b) => endedAt(b) - endedAt(a)).slice(0, RECENT), [own, only, keys, lists])
}
