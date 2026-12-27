import type { Agent } from '@/api/types'
import { ModelSelect } from '@/components/ModelSelect'
import { useAgentModels } from '@/hooks/useAgentModels'

interface AgentModelSelectProps {
  id?: string
  className: string
  agent: Agent | undefined
  /** '' for the agent's own. */
  value: string
  disabled?: boolean
  onSet: (model: string) => void
}

/** The model that a session starts with: the agent's own, or another that it can run. */
export function AgentModelSelect({ id, className, agent, value, disabled, onSet }: AgentModelSelectProps) {
  const { own, list, note } = useAgentModels(agent)
  return (
    <div className="min-w-0 space-y-1">
      <ModelSelect
        key={agent?.name}
        id={id}
        label="Model"
        className={className}
        value={value}
        none={own ? `The agent’s own (${own})` : 'The agent’s own'}
        models={list}
        // The daemon refuses a model that is not among those of the configuration.
        canType={agent?.models.length === 0}
        disabled={disabled || !agent}
        onSet={onSet}
      />
      {note && (
        <p role="status" className="text-xs text-muted-foreground">
          {note}
        </p>
      )}
    </div>
  )
}
