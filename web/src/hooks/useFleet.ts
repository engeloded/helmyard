import { useEffect, useMemo, useState } from 'react'
import { createServerWebSocket, getServers } from '@/api/client'
import type { ServerList, ServerStatus } from '@/api/servers'
import type { Snapshot } from '@/api/types'
import { mergeSnapshots } from '@/lib/serverRef'
import { usePolled } from './usePolled'

const SERVERS_EVERY_MS = 10_000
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
  /** This server's name, and the others. No others, and the app says nothing of servers. */
  selfName: string
  servers: ServerStatus[]
  /** What runs on all of them. Of a server that is not online it is what was known last. */
  snapshot: Snapshot | null
}

const NONE: ServerList = { self: { name: '' }, items: [] }

/** useFleet adds the live lists of the connected servers to that of this one. */
export function useFleet(own: Snapshot | null): Fleet {
  const { data = NONE, reload } = usePolled('servers', '', SERVERS_EVERY_MS, getServers)
  const { items } = data
  const [lists, setLists] = useState<Record<string, Snapshot>>({})
  const [garbled, setGarbled] = useState<Record<string, boolean>>({})
  const online = items.filter((server) => server.state === 'online').map((server) => server.key).join(' ')
  useEffect(() => {
    const stops = online.split(' ').filter(Boolean).map((key) => follow(key, (snapshot) => {
      setGarbled((all) => (Boolean(all[key]) === !snapshot ? all : { ...all, [key]: !snapshot }))
      if (snapshot) setLists((all) => ({ ...all, [key]: snapshot }))
    }, reload))
    return () => stops.forEach((stop) => stop())
  }, [online, reload])
  const snapshot = useMemo(() => own && mergeSnapshots(own, items.flatMap((server) => lists[server.key] ?? [])), [own, items, lists])
  const servers = useMemo(() => items.map((server) => (garbled[server.key] ? { ...server, garbled: true } : server)), [items, garbled])
  return { selfName: data.self.name, servers, snapshot }
}
