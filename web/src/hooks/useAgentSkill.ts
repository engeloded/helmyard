import { useCallback, useEffect, useRef, useState } from 'react'
import { getAgentSkill, installAgentSkill, removeAgentSkill, type AgentSkill, type SkillStatus } from '@/api/agentSkill'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** The optional skill of the agents on this machine. A change is refused when the skill is not as shown. */
export function useAgentSkill() {
  const [skill, setSkill] = useState<AgentSkill | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const gone = useRef(false)

  const load = useCallback(async () => {
    try {
      const read = await getAgentSkill()
      if (!gone.current) setSkill(read)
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

  const change = async (ask: (item: SkillStatus) => Promise<AgentSkill>, item: SkillStatus) => {
    setBusy(true)
    setFailure(null)
    try {
      const next = await ask(item)
      if (!gone.current) setSkill(next)
    } catch (error) {
      if (gone.current) return
      setFailure(error instanceof APIError && error.body.reason === 'skill_changed' ? 'The skill changed since this was shown. Look at it again.' : errorMessage(error))
      await load()
    } finally {
      if (!gone.current) setBusy(false)
    }
  }

  return {
    skill, failure, busy,
    install: (item: SkillStatus) => change(installAgentSkill, item),
    remove: (item: SkillStatus) => change(removeAgentSkill, item),
  }
}
