import { useId } from 'react'
import type { AgentConfig, AgentSettings } from '@/api/agentConfig'
import { inputClass } from '@/components/settings/inputClass'
import { agentName } from '@/lib/agentNames'
import { plainEnds, withText, type AgentDraft } from '@/lib/agentDraft'
import { cn } from '@/lib/utils'

interface Props {
  agent: AgentSettings
  config: AgentConfig
  draft: AgentDraft
  onDraft: (draft: AgentDraft) => void
}

/** The text that the agent reads at the start of every session. */
export function GlobalInstructions({ agent, config, draft, onDraft }: Props) {
  const id = useId()
  // A link can make one file of both agents. Its text is then kept once, under the first of them.
  const sharing = config.agents.filter((one) => one.instructions.path === agent.instructions.path)
  const owner = sharing[0]
  const { instructions } = owner
  const text = plainEnds(draft.text[owner.harness] ?? instructions.text)
  return (
    <section aria-label="Instructions for every session">
      <h4 className="mb-2 px-1.5 text-sm font-semibold">Instructions for every session</h4>
      <div className="glass space-y-1.5 rounded-[1.375rem] p-4">
        <label htmlFor={id} className="break-all font-mono text-xs text-muted-foreground">
          {instructions.path}
          {!instructions.exists && ' (new)'}
        </label>
        {sharing.length > 1 && <p className="text-xs text-muted-foreground">{sharing.map((one) => agentName(one.harness)).join(' and ')} share this file.</p>}
        {instructions.withheld ? (
          <p className="text-sm text-muted-foreground">It is not shown: {instructions.withheld}. Change it on the machine that runs SessionBay.</p>
        ) : (
          <textarea
            id={id}
            aria-label={`Instructions of ${agentName(agent.harness)}`}
            className={cn(inputClass, 'font-mono md:text-[13px]')}
            rows={Math.min(18, Math.max(5, text.split('\n').length))}
            value={text}
            onChange={(e) => onDraft(withText(draft, owner, e.target.value))}
            spellCheck={false}
          />
        )}
      </div>
    </section>
  )
}
