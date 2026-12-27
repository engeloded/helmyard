import { useEffect, useState } from 'react'
import { getActionPrompt } from '@/api/client'
import type { ActionPrompt, Ticket, TicketAction } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** The action of a ticket that the user wants to start. */
export interface TicketStart {
  ticket: Ticket
  action: TicketAction
}

/** The action's prompt, filled in by the daemon for the ticket and an agent: at first the
 *  action's own agent. */
export function useActionPrompt(start: TicketStart | undefined) {
  // A new object for every question, so that one asked again is sent again.
  const [question, setQuestion] = useState<{ agent?: string }>({})
  // The last good answer stays shown while another is read.
  const [answer, setAnswer] = useState<ActionPrompt | null>(null)
  const [reply, setReply] = useState<{ to: typeof question; agent?: string; error?: string } | null>(null)
  const action = start?.action.name
  const key = start?.ticket.key

  useEffect(() => {
    if (!action || !key) return
    let left = false
    getActionPrompt(action, key, question.agent).then(
      (next) => {
        if (left) return
        setAnswer(next)
        setReply({ to: question, agent: next.agent })
      },
      (failure: unknown) => !left && setReply({ to: question, error: errorMessage(failure) }),
    )
    return () => {
      left = true
    }
  }, [action, key, question])

  return {
    answer,
    error: reply?.to === question ? (reply.error ?? null) : null,
    /** Whether the answer shown is the one for this agent. */
    isFor: (agent: string | undefined) => reply?.to === question && reply.agent === agent,
    ask: (agent: string | undefined) => setQuestion({ agent }),
  }
}
