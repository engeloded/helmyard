import { useEffect, useState } from 'react'
import { getAgents } from '@/api/client'
import type { Agents } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** The agents of a server, '' for this one. Until it answers there are none, and never another's. */
export function useAgentsOf(server: string): { agents: Agents | null; error: string | null } {
  const [answer, setAnswer] = useState<{ of: string; agents: Agents | null; error: string | null } | null>(null)
  useEffect(() => {
    let left = false
    getAgents(server).then(
      (agents) => !left && setAnswer({ of: server, agents, error: null }),
      (failure: unknown) => !left && setAnswer({ of: server, agents: null, error: errorMessage(failure) }),
    )
    return () => {
      left = true
    }
  }, [server])
  return answer?.of === server ? answer : { agents: null, error: null }
}
