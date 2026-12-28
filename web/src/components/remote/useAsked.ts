import { useCallback, useEffect, useRef, useState } from 'react'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

interface State<T> {
  data?: T
  failure?: { says: string; reason?: string; command?: string }
  asking: boolean
}

/** How far this machine is with the program of a way: asked when shown, after a change that did not happen,
 *  and on the user's wish. Never on a clock. `ask` has to be the same at each render. */
export function useAsked<T>(ask: () => Promise<T>, busy: boolean) {
  const [state, setState] = useState<State<T>>({ asking: true })
  const latest = useRef(0)
  const look = useCallback(async () => {
    const turn = ++latest.current
    setState((old) => ({ ...old, asking: true }))
    try {
      const data = await ask()
      if (turn === latest.current) setState({ data, asking: false })
    } catch (error) {
      const { reason, command } = error instanceof APIError ? error.body : {}
      if (turn === latest.current) setState({ failure: { says: errorMessage(error), reason, command }, asking: false })
    }
  }, [ask])
  useEffect(() => {
    if (!busy) void look()
  }, [busy, look])
  return { ...state, look }
}
