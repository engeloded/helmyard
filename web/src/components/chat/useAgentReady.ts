import { useEffect, useState } from 'react'
import { getAgentReady } from '@/api/client'

const READY_MS = 1000

/**
 * useAgentReady reports whether the agent has started, so that it can take a first message:
 * null while nobody can tell. It asks while `active`, until the answer is yes.
 */
export function useAgentReady(sessionId: string, active: boolean): boolean | null {
  const [ready, setReady] = useState<boolean | null>(null)
  useEffect(() => {
    if (!active) return
    let closed = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const look = async () => {
      let found: boolean | null = null
      try {
        found = (await getAgentReady(sessionId)).ready
      } catch {
        // Nothing is held back then: the daemon looks at the screen before it types.
      }
      if (closed) return
      setReady(found)
      if (found !== true) timer = setTimeout(() => void look(), READY_MS)
    }
    void look()
    return () => {
      closed = true
      clearTimeout(timer)
      setReady(null) // the next run starts anew
    }
  }, [sessionId, active])
  return active ? ready : null
}
