import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { AgentConfig, AgentPlan } from '@/api/agentConfig'
import type { Harness } from '@/api/types'
import { getAgentConfig, previewAgentConfig, saveAgentConfig } from '@/api/client'
import { changesOf, NO_DRAFT, rebase, type AgentDraft } from '@/lib/agentDraft'
import { errorMessage } from '@/lib/errorMessage'

/** The agents' own configuration, what the user changes of it, and what a save would do. The agents
 *  themselves are asked for it, so it is read only once `open` says that it is looked at, and anew
 *  each time unless there are changes. */
export function useAgentConfig(open: boolean, onSaved: () => void) {
  const [config, setConfig] = useState<AgentConfig | null>(null)
  const [draft, setDraft] = useState<AgentDraft>(NO_DRAFT)
  const [plan, setPlan] = useState<AgentPlan | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const gone = useRef(false)
  /** The one reading that is under way. */
  const loading = useRef<Promise<boolean> | null>(null)
  const latest = useRef({ config, draft })
  latest.current = { config, draft }

  /** Gives whether it went well, and the page is still there to go on. */
  const run = useCallback(async (work: () => Promise<void>): Promise<boolean> => {
    setBusy(true)
    setFailure(null)
    try {
      await work()
      return !gone.current
    } catch (error) {
      if (gone.current) return false
      setPlan(null)
      setFailure(errorMessage(error))
      return false
    } finally {
      if (!gone.current) setBusy(false)
    }
  }, [])

  /** Reads the files again. What the user chose stays, but not a text from before: it was made of an
   *  older one. A text that is typed while it reads stays too. */
  const load = useCallback(() => {
    loading.current ??= run(async () => {
      const before = latest.current.draft.text
      const read = await getAgentConfig()
      if (gone.current) return
      const { config: was, draft: now } = latest.current
      const typed = Object.fromEntries(Object.entries(now.text).filter(([harness, text]) => text !== before[harness as Harness]))
      const next = rebase(was, read, { ...now, text: typed })
      setConfig(next.config)
      setDraft(next.draft)
    }).finally(() => {
      loading.current = null
    })
    return loading.current
  }, [run])
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  const changes = useMemo(() => (config ? changesOf(config, draft) : {}), [config, draft])
  const dirty = Object.keys(changes).length > 0
  const isClean = useRef(true)
  isClean.current = !dirty
  useEffect(() => {
    if (open && isClean.current) void load()
  }, [open, load])

  /** Shows what a save would do, or finds that the files have it all already. */
  const review = async (): Promise<'plan' | 'same' | 'failed'> => {
    let found: 'plan' | 'same' = 'same'
    const isDone = await run(async () => {
      const next = await previewAgentConfig(changes)
      if (gone.current) return
      if (next.files.length > 0) {
        found = 'plan'
        setPlan(next)
      } else setDraft(NO_DRAFT)
    })
    return isDone ? found : 'failed'
  }
  const save = () =>
    run(async () => {
      if (!plan) return
      let read: AgentConfig
      try {
        read = await saveAgentConfig(changes, plan.id)
      } catch (error) {
        // Some of the files can be saved already, which another try must not ask for again.
        const now = await getAgentConfig().catch(() => null)
        if (now && !gone.current) {
          const left = rebase(config, now, draft)
          setConfig(left.config)
          setDraft(left.draft)
        }
        throw error
      }
      if (gone.current) return
      setConfig(read)
      setDraft(NO_DRAFT)
      setPlan(null)
      onSaved()
    })
  const discard = () => {
    setDraft(NO_DRAFT)
    setFailure(null)
  }
  return { config, draft, setDraft, dirty, plan, closePlan: () => setPlan(null), failure, busy, load, review, save, discard }
}
