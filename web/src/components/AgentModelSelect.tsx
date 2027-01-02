import type { Agent } from '@/api/types'
import { ModelSelect } from '@/components/ModelSelect'
import { effortName } from '@/components/chat/chatSetup'
import { useAgentModels } from '@/hooks/useAgentModels'
import { cn } from '@/lib/utils'

/** '' for the agent's own. */
export interface ModelChoice {
  model: string
  effort: string
}

export const OWN_CHOICE: ModelChoice = { model: '', effort: '' }

interface AgentModelSelectProps {
  id?: string
  className: string
  agent: Agent | undefined
  /** The server that has the agent, '' or none for this one. */
  server?: string
  value: ModelChoice
  disabled?: boolean
  onSet: (choice: ModelChoice) => void
}

/** The model that a session starts with, the agent's own or another that it can run, and how much
 *  that one thinks. */
export function AgentModelSelect({ id, className, agent, server, value, disabled, onSet }: AgentModelSelectProps) {
  const { own, list, note, effortsOf } = useAgentModels(agent, server)
  const efforts = effortsOf(value.model)
  return (
    <div className="min-w-0 space-y-1">
      <div className="flex flex-wrap items-start gap-2">
        <div className="min-w-0 flex-[2_1_12rem]">
          <ModelSelect
            key={`${server} ${agent?.name}`}
            id={id}
            label="Model"
            className={className}
            value={value.model}
            none={own ? `The agent’s own (${own})` : 'The agent’s own'}
            models={list}
            // The daemon refuses a model that is not among those of the configuration.
            canType={agent?.models.length === 0}
            disabled={disabled || !agent}
            // Another model can have other efforts.
            onSet={(model) => onSet({ model, effort: effortsOf(model).includes(value.effort) ? value.effort : '' })}
          />
        </div>
        {efforts.length > 0 && (
          <select
            aria-label="Effort"
            title="How much the model thinks. More takes longer and uses more tokens."
            className={cn(className, 'w-auto flex-[1_1_9rem]')}
            value={value.effort}
            disabled={disabled}
            onChange={(e) => onSet({ model: value.model, effort: e.target.value })}
          >
            <option value="">Usual effort</option>
            {efforts.map((effort) => (
              <option key={effort} value={effort}>
                {`Effort: ${effortName(effort)}`}
              </option>
            ))}
          </select>
        )}
      </div>
      {note && (
        <p role="status" className="text-xs text-muted-foreground">
          {note}
        </p>
      )}
    </div>
  )
}
