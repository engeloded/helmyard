import { useEffect, useState } from 'react'
import type { AgentConfig } from '@/api/agentConfig'
import { getAgentConfig, getAgentModels } from '@/api/client'
import type { Agent, AgentModel } from '@/api/types'
import { modelLabel } from '@/lib/modelLabel'

export interface AgentModels {
  /** What the agent runs without a choice, '' when that is not known. */
  own: string
  list: { value: string; label: string }[]
  /** The efforts that a model can have, the least first; '' is the agent's own model. */
  effortsOf: (model: string) => string[]
  /** Why the list is not there. */
  note?: string
}

/** Claude also lists its own choice, which is the first entry already. */
const DEFAULT = 'default'

type Asked<T> = T | 'failed' | null

/** The models of the agent: those that SessionBay's configuration lists, or else those that the
 *  installed program or the agent's gateway offers, as in the Settings. What the agent's own settings
 *  say is known of this server only. */
export function useAgentModels(agent: Agent | undefined, server = ''): AgentModels {
  const [config, setConfig] = useState<Asked<AgentConfig>>(null)
  const [offered, setOffered] = useState<{ agent: string; server: string; models: AgentModel[] | 'failed' } | null>(null)
  const isListed = agent !== undefined && agent.models.length > 0
  const readsOwn = agent !== undefined && !isListed && !server
  // Also for a list of the configuration, which has only what the agent calls them.
  const asks = agent?.name ?? null

  useEffect(() => {
    if (!readsOwn) return
    let left = false
    getAgentConfig().then(
      (read) => !left && setConfig(read),
      () => !left && setConfig('failed'),
    )
    return () => {
      left = true
    }
  }, [readsOwn])

  useEffect(() => {
    if (asks === null) return
    let left = false
    getAgentModels(asks, server).then(
      (models) => !left && setOffered({ agent: asks, server, models }),
      () => !left && setOffered({ agent: asks, server, models: 'failed' }),
    )
    return () => {
      left = true
    }
  }, [asks, server])

  if (!agent) return { own: '', list: [], effortsOf: () => [] }
  const answer = offered?.agent === asks && offered.server === server ? offered.models : null
  const models = Array.isArray(answer) ? answer : []
  const effortsOf = (model: string) => effortsFor(models, model || (agent.models[0] ?? DEFAULT))
  if (isListed) return { own: nameOf(agent.models[0], models), list: agent.models.map((model) => ({ value: model, label: nameOf(model, models) })), effortsOf }
  const own = server ? '' : ownOf(agent, config, models)
  if (answer === null) return { own, list: [], effortsOf, note: 'Asking the agent for its models…' }
  const list = models.filter((model) => model.id !== DEFAULT).map((model) => ({ value: model.id, label: modelLabel(model.name, model.runs) }))
  return { own, list, effortsOf, note: list.length === 0 ? 'The agent did not tell its models. Another one can be typed.' : undefined }
}

/** As the daemon has it: of a model that the agent did not list, or lists without any, nobody knows
 *  the efforts, so these are all that the agent has. */
function effortsFor(models: AgentModel[], id: string): string[] {
  const own = models.find((model) => model.id === id)?.efforts
  return own?.length ? own : [...new Set(models.flatMap((model) => model.efforts ?? []))]
}

/** The model of the agent's own settings, or what the agent takes when they name none. */
function ownOf(agent: Agent, config: Asked<AgentConfig>, models: AgentModel[]): string {
  const settings = config === null || config === 'failed' ? undefined : config.agents.find((one) => one.harness === agent.harness)
  if (!settings || settings.problem) return ''
  const set = settings.values.model
  if (set === undefined || set === DEFAULT) return models.find((model) => model.id === DEFAULT)?.runs ?? ''
  return nameOf(String(set), models)
}

function nameOf(id: string, models: AgentModel[]): string {
  const model = models.find((one) => one.id === id)
  return model ? modelLabel(model.name, model.runs) : id
}
