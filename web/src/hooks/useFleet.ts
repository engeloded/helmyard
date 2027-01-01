import { useCallback, useEffect, useMemo, useState } from 'react'
import { createServerWebSocket, getServers, reconnectServer } from '@/api/client'
import type { ServerList, ServerStatus } from '@/api/servers'
import type { Snapshot } from '@/api/types'
import { mergeSnapshots } from '@/lib/serverRef'
import { usePolled } from './usePolled'

const SERVERS_EVERY_MS = 10_000
/** While one is away, so that the page soon knows that it is back. */
const AWAY_EVERY_MS = 3_000
const FIRST_PAUSE_MS = 1_000
const LAST_PAUSE_MS = 30_000

/** Follows the live list of a server until the returned function is called. */
function follow(server: string, onSnapshot: (snapshot: Snapshot | null) => void, onLost: () => void): () => void {
  let pause = FIRST_PAUSE_MS
  let timer: ReturnType<typeof setTimeout> | undefined
  let socket: WebSocket
  const connect = () => {
    socket = createServerWebSocket(server, (snapshot) => {
      pause = FIRST_PAUSE_MS
      onSnapshot(snapshot)
    })
    socket.onclose = () => {
      onLost()
      timer = setTimeout(connect, pause)
      pause = Math.min(pause * 2, LAST_PAUSE_MS)
    }
  }
  connect()
  return () => {
    clearTimeout(timer)
    socket.onclose = null
    socket.close()
  }
}

export interface Fleet {
  /** This server's name, and the others, absent until they are known. No others, and the app says
   *  nothing of servers. */
  selfName: string
  servers?: ServerStatus[]
  refreshServers: () => void
  /** Tries now to reach one that is away. */
  retryServer: (server: string) => void
  /** What runs on all of them. Of a server that is not online it is what was known last. */
  snapshot: Snapshot | null
}

const NONE: ServerList = { self: { name: '' }, items: [] }

/** useFleet adds the live lists of the connected servers to that of this one. */
export function useFleet(own: Snapshot | null): Fleet {
  const [isAnyAway, setIsAnyAway] = useState(false)
  const { data, reload } = usePolled('servers', '', isAnyAway ? AWAY_EVERY_MS : SERVERS_EVERY_MS, getServers)
  const { self, items } = data ?? NONE
  const [lists, setLists] = useState<Record<string, Snapshot>>({})
  const [garbled, setGarbled] = useState<Record<string, boolean>>({})
  useEffect(() => setIsAnyAway(items.some(({ state }) => state !== 'online' && state !== 'attention')), [items])
  const online = items.filter((server) => server.state === 'online').map((server) => server.key).join(' ')
  useEffect(() => {
    const stops = online.split(' ').filter(Boolean).map((key) => follow(key, (snapshot) => {
      setGarbled((all) => (Boolean(all[key]) === !snapshot ? all : { ...all, [key]: !snapshot }))
      if (snapshot) setLists((all) => ({ ...all, [key]: snapshot }))
    }, reload))
    return () => stops.forEach((stop) => stop())
  }, [online, reload])
  const snapshot = useMemo(() => own && mergeSnapshots(own, items.flatMap((server) => lists[server.key] ?? [])), [own, items, lists])
  const isKnown = data !== undefined
  const servers = useMemo(
    () =>
      isKnown
        ? items.map((server) => ({ ...server, garbled: garbled[server.key] || undefined, left_out: lists[server.key]?.left_out || undefined, listed: Boolean(lists[server.key]) }))
        : undefined,
    [isKnown, items, garbled, lists],
  )
  // How it went is in the list either way.
  const retryServer = useCallback((server: string) => void reconnectServer(server).then(reload, reload), [reload])
  return { selfName: self.name, servers, refreshServers: reload, retryServer, snapshot }
}
