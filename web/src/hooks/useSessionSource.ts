import { useMemo } from 'react'
import type { LiveSession, Snapshot, Wait } from '@/api/types'
import { useShell } from '@/routes/shellContext'

/** A Helmyard whose sessions are in the list. */
export interface ListServer {
  key: string
  name: string
  online: boolean
  /** When it last answered. */
  lastSeen?: string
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
  group?: { key: string; title: string }
  /** The ref of the session that looks after it. */
  helperOf?: string
  /** This is the last that is known: its server does not answer. */
  stale?: boolean
}

/** A wait of an agent that the app did not start, which has no page. */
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
  /** Asks a server again that did not answer. */
  retry?: (server: string) => void
}

/** The server that serves this page. */
const HERE: ListServer = { key: '', name: '', online: true }

export function listedOf(snapshot: Snapshot | null): Listed {
  if (!snapshot) return { sessions: [], outside: [] }
  const waits = new Map(snapshot.needs_you.flatMap((wait) => (wait.ledger_id ? [[wait.ledger_id, wait] as const] : [])))
  const groups = new Map(snapshot.groups.flatMap((group) => group.session_ids.map((id) => [id, { key: group.key, title: group.title }] as const)))
  const live = new Set(snapshot.sessions.map((s) => s.id))
  return {
    sessions: snapshot.sessions.map((session) => ({
      ref: session.id, server: HERE.key, session, wait: waits.get(session.id), group: groups.get(session.id), helperOf: session.helper_of,
    })),
    outside: snapshot.needs_you.filter((wait) => !wait.ledger_id || !live.has(wait.ledger_id)).map((wait) => ({ server: HERE.key, wait })),
  }
}

/** useSessionSource is where the simple view gets its sessions, and the one place that knows from which
 *  server they come. Now it is this one alone; more servers are more entries here. */
export function useSessionSource(): SessionSource {
  const { snapshot } = useShell()
  return useMemo(() => ({ servers: [HERE], ...listedOf(snapshot) }), [snapshot])
}
