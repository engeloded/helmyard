import { useCallback, useEffect, useRef, useState } from 'react'
import { approveHooks, getHooks, installHooks } from '@/api/client'
import { APIError } from '@/api/types'
import type { HookStatus } from '@/api/setup'
import { errorMessage } from '@/lib/errorMessage'

/** The hooks of the agents on this machine. A change does only what is shown: the plans go along. */
export function useAgentHooks() {
  const [items, setItems] = useState<HookStatus[] | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const gone = useRef(false)

  const load = useCallback(async () => {
    try {
      const read = await getHooks()
      if (!gone.current) setItems(read)
    } catch (error) {
      if (!gone.current) setFailure(errorMessage(error))
    }
  }, [])
  useEffect(() => {
    gone.current = false
    void load()
    return () => {
      gone.current = true
    }
  }, [load])

  const change = async (state: HookStatus['state'], ask: (plan: string[]) => Promise<HookStatus[]>) => {
    setBusy(true)
    setFailure(null)
    try {
      const next = await ask((items ?? []).filter((item) => item.state === state).flatMap((item) => item.plan))
      if (!gone.current) setItems(next)
    } catch (error) {
      if (gone.current) return
      setFailure(error instanceof APIError && error.body.reason === 'hooks_changed' ? 'The files changed since this was shown. Look at it again.' : errorMessage(error))
      await load()
    } finally {
      if (!gone.current) setBusy(false)
    }
  }

  return { items, failure, busy, install: () => change('missing', installHooks), approve: () => change('unapproved', approveHooks) }
}
