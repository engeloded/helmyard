import { useCallback, useEffect, useRef, useState } from 'react'
import { getTailscale } from '@/api/client'
import type { TailscaleStatus } from '@/api/remote'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

interface State {
  data?: TailscaleStatus
  failure?: { says: string; reason?: string; command?: string }
  asking: boolean
}

/** How far this machine is with Tailscale: asked when shown, after a change that did not happen, and on
 *  the user's wish. Never on a clock. */
export function useTailscale(busy: boolean) {
  const [state, setState] = useState<State>({ asking: true })
  const latest = useRef(0)
  const look = useCallback(async () => {
    const turn = ++latest.current
    setState((old) => ({ ...old, asking: true }))
    try {
      const data = await getTailscale()
      if (turn === latest.current) setState({ data, asking: false })
    } catch (error) {
      const { reason, command } = error instanceof APIError ? error.body : {}
      if (turn === latest.current) setState({ failure: { says: errorMessage(error), reason, command }, asking: false })
    }
  }, [])
  useEffect(() => {
    if (!busy) void look()
  }, [busy, look])
  return { ...state, look }
}
