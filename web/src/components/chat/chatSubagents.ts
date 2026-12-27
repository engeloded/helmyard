import { createContext, useCallback } from 'react'
import { getChatSubagents } from '@/api/client'
import type { ChatSubagent } from '@/api/types'
import type { ChatCall } from './chatBlocks'
import { usePolled } from './usePolled'

/** `ended`: it left the list, so nobody says any more how it ended. */
export type SubagentState = ChatSubagent['state'] | 'ended'

/** One whose conversation can be opened. */
export type Subagent = Omit<ChatSubagent, 'state'> & { id: string; state: SubagentState }

/** So long the list may not know one yet that a call in the conversation has started. */
const UNLISTED_MS = 10_000

/** openedNow is the open subagent as the list has it, or as it was `last` seen there. One that left
 *  the list does not work any more. */
export function openedNow(opened: Subagent, listed: ChatSubagent[] | null, last: Subagent | null): Subagent {
  const now = listed?.find((a) => a.id === opened.id)
  if (now) return { ...opened, ...now, id: opened.id }
  const known = last ?? opened
  const isNew = !last && Date.now() - Date.parse(opened.started_at ?? '') < UNLISTED_MS
  return known.state === 'running' && listed && !isNew ? { ...known, state: 'ended' } : known
}

/** The subagent whose conversation is shown, empty for the session's own. */
export const ChatAgent = createContext('')

/** Opens the subagent that a call started, null for a call whose subagent is not known. */
export const OpenSubagent = createContext<(call: ChatCall) => (() => void) | null>(() => null)

/** useSubagents lists the subagents that run and those that ended since the user's last message,
 *  null before that is known. Those of an agent that does not run are read once. */
export const useSubagents = (sessionId: string, active: boolean, live: boolean): ChatSubagent[] | null =>
  usePolled(useCallback(() => getChatSubagents(sessionId), [sessionId]), active, live)

/** subagentOf is the one that a call in the conversation started, null when nobody knows it yet.
 *  An older one is not in the list, but the call says how it ended. */
export function subagentOf(call: ChatCall, listed: ChatSubagent[]): Subagent | null {
  if (call.tool.verb !== 'agent') return null
  const known = listed.find((a) => a.call === call.tool.id || (a.id && a.id === call.result?.task))
  const id = known?.id ?? call.result?.task
  if (!id) return null
  return known ? { ...known, id } : { id, call: call.tool.id ?? '', title: call.tool.target, state: call.result?.status ?? 'running', started_at: call.startedAt, ended_at: call.endedAt }
}

export const countRunning = (agents: ChatSubagent[]) => agents.filter((a) => a.state === 'running').length
