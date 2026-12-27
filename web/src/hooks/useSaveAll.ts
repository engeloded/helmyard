import { useState } from 'react'
import { newPowers, type Power } from '@/lib/config/formPlan'
import type { useAgentConfig } from './useAgentConfig'
import type { Settings } from './useSettings'

interface Given {
  settings: Settings
  agents: ReturnType<typeof useAgentConfig>
  hasConfig: boolean
  onSaved: () => void
  /** The agents' own files could not be looked at or saved. Then the config file is not saved either. */
  onAgentsFailed: () => void
}

/** One save for the config file and the agents' own files. It asks all there is to ask before it
 *  writes anything. The config file is last, since a restart can follow it. */
export function useSaveAll({ settings, agents, hasConfig, onSaved, onAgentsFailed }: Given) {
  const [powers, setPowers] = useState<Power[] | null>(null)
  const [apply, setApply] = useState(false)
  const [held, setHeld] = useState(false)

  // Nothing can be changed while it is under way: it works with what there was at its start.
  const hold = async (work: () => Promise<void>) => {
    setHeld(true)
    try {
      await work()
    } finally {
      setHeld(false)
    }
  }
  const saveConfig = async (restarts: boolean) => {
    if (!hasConfig) return
    const saved = await settings.save()
    if (!saved) return
    if (restarts && saved.restart.needed && saved.restart.available) await settings.apply(saved)
    else onSaved()
  }
  const afterPowers = async (restarts: boolean) => {
    setPowers(null)
    const answer = agents.dirty ? await agents.review() : 'same'
    if (answer === 'failed') onAgentsFailed()
    // With a plan, its dialog goes on.
    if (answer === 'same') await saveConfig(restarts)
  }

  return {
    held,
    powers,
    apply,
    start: (restarts: boolean) =>
      hold(async () => {
        setApply(restarts)
        if (!hasConfig) return afterPowers(restarts)
        const checked = await settings.review()
        if (!checked) return
        const list = newPowers(settings.file?.settings ?? null, checked.settings)
        if (list.length > 0) setPowers(list)
        else await afterPowers(restarts)
      }),
    acceptPowers: () => hold(() => afterPowers(apply)),
    refusePowers: () => setPowers(null),
    acceptPlan: () =>
      hold(async () => {
        if (await agents.save()) await saveConfig(apply)
        else onAgentsFailed()
      }),
  }
}
