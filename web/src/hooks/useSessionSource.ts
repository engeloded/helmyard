import { useMemo } from 'react'
import type { ServerStatus } from '@/api/servers'
import type { GroupKind, LiveSession, Snapshot, Wait } from '@/api/types'
import { serverTrouble } from '@/components/ServerLabel'
import { serverOf } from '@/lib/serverRef'
import { startersOf } from '@/lib/sessionTree'
import { waitFor } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'

/** A SessionBay whose sessions are in the list. */
export interface ListServer {
  key: string
  name: string
  online: boolean
  /** When it last answered. */
  lastSeen?: string
  /** What is wrong with it, in words. */
  trouble?: string
  /** Its sessions are known. Until then what waits there is no news. */
  listed: boolean
}

/** One session of the list, on whichever server. */
export interface ListedSession {
  /** What stands in its address, /sessions/{ref}. No two servers have the same. */
  ref: string
  /** The key of its server. */
  server: string
  session: LiveSession
  /** What it waits for. */
  wait?: Wait
  /** The key is unique across servers. */
  group?: { key: string; title: string; kind?: GroupKind }
  /** The ref of the session that looks after it. */
  helperOf?: string
  /** The live sessions above it, the nearest first, also those that a filter hides. */
  starters?: LiveSession[]
  /** This is the last that is known: its server does not answer. */
  stale?: boolean
}

/** A wait of an agent that the app did not start, which has no page. None of a server that is away: nobody
 *  knows whether it still waits. */
export interface OutsideWait {
  server: string
  wait: Wait
}

export interface Listed {
  sessions: ListedSession[]
  outside: OutsideWait[]
}

export interface SessionSource extends Listed {
  /** Names and a filter show only from two on. */
  servers: ListServer[]
  /** The sessions of all servers that answer are in the list. */
  isWhole: boolean
  /** Asks a server again that did not answer. */
  retry?: (server: string) => void
}

/** The servers of the list, this one first. */
export const listServers = (others: ServerStatus[], selfName = '', isListed = true): ListServer[] => [
  { key: '', name: selfName || 'This server', online: true, listed: isListed },
  ...others.map((server) => ({
    key: server.key, name: server.name, online: server.state === 'online', lastSeen: server.seen_at, trouble: serverTrouble(server) || undefined, listed: Boolean(server.listed),
  })),
]

export function listedOf(snapshot: Snapshot | null, away: ReadonlySet<string> = new Set()): Listed {
  if (!snapshot) return { sessions: [], outside: [] }
  const groups = new Map(snapshot.groups.flatMap((group) => group.session_ids.map((id) => [id, { key: group.key, title: group.title, kind: group.kind }] as const)))
  const byId = new Map(snapshot.sessions.map((s) => [s.id, s]))
  return {
    sessions: snapshot.sessions.map((session) => {
      const server = serverOf(session.id)
      return { ref: session.id, server, session, wait: waitFor(snapshot, session.id), group: groups.get(session.id), helperOf: session.helper_of, starters: startersOf(session, byId), ...(away.has(server) && { stale: true }) }
    }),
    outside: snapshot.needs_you.filter((wait) => !away.has(serverOf(wait.key))).filter((wait) => !wait.ledger_id || !byId.has(wait.ledger_id)).map((wait) => ({ server: serverOf(wait.key), wait })),
  }
}

/** useSessionSource is where the session lists get their sessions, and the one place that knows from which
 *  server they come. */
export function useSessionSource(): SessionSource {
  const { snapshot, servers, selfName, retryServer } = useShell()
  return useMemo(() => {
    const all = listServers(servers ?? [], selfName, snapshot !== null)
    // Before the servers are known, nobody knows whether there are more.
    const isWhole = servers !== undefined && all.every((server) => server.listed || !server.online)
    return { servers: all, isWhole, retry: retryServer, ...listedOf(snapshot, new Set(all.filter((server) => !server.online).map(({ key }) => key))) }
  }, [snapshot, servers, selfName, retryServer])
}
