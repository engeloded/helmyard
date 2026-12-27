import { useEffect, useState } from 'react'
import { findConversations } from '@/api/client'
import type { ConversationList } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** How long typing must pause before the daemon is asked. */
const SEARCH_DELAY_MS = 250
/** The pause before the daemon is asked to look at more of them. */
const GO_ON_MS = 150

export interface FoundConversations {
  /** What was found last, also while another search runs. */
  list: ConversationList | null
  error: string | null
  /** The daemon still looks for some. */
  searching: boolean
}

/** useConversations searches the conversations of an agent on a server, '' for this one. The daemon reads a part of them for each
 *  question, so it is asked again until it has looked at all; what it found shows meanwhile. */
export function useConversations(agent: string | undefined, query: string, limit: number, server = ''): FoundConversations {
  const asked = JSON.stringify([server, agent, query, limit])
  const whose = `${server} ${agent}`
  const [answer, setAnswer] = useState<{ to: string; whose?: string; list: ConversationList | null; error: string | null }>({ to: '', list: null, error: null })

  useEffect(() => {
    if (!agent) return
    const stop = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    const ask = async () => {
      try {
        const list = await findConversations(agent, query, limit, stop.signal, server)
        if (stop.signal.aborted) return
        setAnswer({ to: asked, whose, list, error: null })
        if (list.unread > 0) timer = setTimeout(() => void ask(), GO_ON_MS)
      } catch (failure) {
        if (!stop.signal.aborted) setAnswer({ to: asked, whose, list: null, error: errorMessage(failure) })
      }
    }
    timer = setTimeout(() => void ask(), query ? SEARCH_DELAY_MS : 0)
    return () => {
      stop.abort()
      clearTimeout(timer)
    }
  }, [agent, query, limit, server, whose, asked])

  // Another agent's or server's are never shown as this one's.
  const list = answer.whose === whose ? answer.list : null
  const current = answer.to === asked
  return { list, error: current ? answer.error : null, searching: Boolean(agent) && (!current || (list?.unread ?? 0) > 0) }
}
