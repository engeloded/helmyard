import { useRef } from 'react'
import { X } from 'lucide-react'
import type { AgentConfig, AgentSettings } from '@/api/agentConfig'
import type { Harness } from '@/api/types'
import { Button } from '@/components/ui/button'
import type { useAgentConfig } from '@/hooks/useAgentConfig'
import { agentName } from '@/lib/agentNames'
import { countsFor, hasDraft, type AgentDraft } from '@/lib/agentDraft'
import { OWN_SETTINGS } from '@/lib/config/sections'
import { AgentFieldRow } from './AgentFieldRow'
import { GlobalInstructions } from './GlobalInstructions'
import { McpServers } from './McpServers'
import { Tip } from '@/components/ui/tip'

/** The cards of an agent's settings. One that no card names is under More. */
const CARDS = [
  { title: 'Model', ids: ['model', 'effort', 'claude_thinking', 'codex_plan_effort', 'codex_summary', 'codex_verbosity'] },
  { title: 'Permissions', ids: ['permissions', 'codex_reviewer', 'sandbox', 'claude_sandbox_auto', 'codex_network'] },
  { title: 'Subagents', ids: ['subagents', 'subagent_model', 'subagent_effort', 'codex_threads'] },
  { title: 'Sessions', ids: ['claude_compact', 'claude_memory', 'codex_web', 'claude_language', 'claude_updates'] },
]

interface OneProps {
  agent: AgentSettings
  config: AgentConfig
  draft: AgentDraft
  onDraft: (draft: AgentDraft) => void
  onClose: () => void
}

/** Everything of one agent, and nothing of the other. */
function OneAgent({ agent, config, draft, onDraft, onClose }: OneProps) {
  const fields = config.fields.filter((field) => field.agents[agent.harness])
  const named = CARDS.flatMap(({ ids }) => ids)
  const cards = [
    ...CARDS.map(({ title, ids }) => ({ title, fields: ids.flatMap((id) => fields.filter((field) => field.id === id)) })),
    { title: 'More', fields: fields.filter(({ id }) => !named.includes(id)) },
  ]
  return (
    <div className="space-y-6">
      <div className="space-y-1 px-1.5 text-sm">
        <div className="flex items-center justify-between gap-3">
          <p className="min-w-0 break-all font-mono text-xs text-muted-foreground">{agent.path}</p>
          <Tip label="Close">
            <Button variant="ghost" size="icon" className="min-tap-44 shrink-0" aria-label={`Close the settings of ${agentName(agent.harness)}`} onClick={onClose}>
              <X aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        </div>
        {agent.problem && (
          <p role="alert" className="break-words text-destructive-text">
            {agent.problem}
          </p>
        )}
        {agent.notes.map((note) => (
          <p key={note} className="break-words text-muted-foreground">
            {note}
          </p>
        ))}
      </div>
      {!agent.problem &&
        cards.map(({ title, fields: all }) => {
          // A change that is not saved yet stays in sight.
          const shown = all.filter((field) => countsFor(agent, field, config, draft) || draft.set[agent.harness]?.[field.id] !== undefined)
          const kept = all.filter((field) => !shown.includes(field) && agent.values[field.id] !== undefined)
          if (shown.length === 0) return null
          return (
            <section key={title} aria-label={title}>
              <h4 className="mb-2 px-1.5 text-sm font-semibold">{title}</h4>
              <div className="glass divide-y divide-border rounded-[1.375rem] px-4">
                {shown.map((field) => (
                  <AgentFieldRow key={field.id} field={field} agent={agent} draft={draft} onDraft={onDraft} />
                ))}
                {kept.length > 0 && <p className="py-3 text-xs text-muted-foreground">Not in use now, but kept in the file: {kept.map(({ label }) => label).join(', ')}.</p>}
              </div>
            </section>
          )
        })}
      {!agent.problem && <McpServers agent={agent} draft={draft} onDraft={onDraft} />}
      <GlobalInstructions agent={agent} config={config} draft={draft} onDraft={onDraft} />
    </div>
  )
}

interface Props {
  agents: ReturnType<typeof useAgentConfig>
  disabled: boolean
  /** The agent whose settings are shown: none until the user chooses one. */
  chosen?: Harness
  /** undefined closes the one that is shown. Its changes stay. */
  onChoose: (harness: Harness | undefined) => void
}

/** The settings of Claude Code and Codex themselves, in their own files, an agent at a time. */
export function OwnSettings({ agents, disabled, chosen, onChoose }: Props) {
  const { config, draft, setDraft, failure, load } = agents
  const agent = config?.agents.find((one) => one.harness === chosen)
  const buttons = useRef<HTMLDivElement>(null)
  const close = () => {
    // What had the focus goes away.
    buttons.current?.querySelector<HTMLElement>('[aria-pressed="true"]')?.focus()
    onChoose(undefined)
  }
  return (
    <section id={OWN_SETTINGS} aria-labelledby={`${OWN_SETTINGS}-title`} className="scroll-mt-32 space-y-4 pt-2 md:scroll-mt-20">
      <div className="px-1.5">
        <h3 id={`${OWN_SETTINGS}-title`} className="text-base font-semibold tracking-[-0.01em]">
          The agents’ own settings
        </h3>
        <p className="max-w-prose text-sm text-muted-foreground">They hold for every session on this machine, also outside SessionBay. A project’s own settings count more.</p>
      </div>

      {!config && !failure && <p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Asking the agents for their settings…</p>}
      {failure && (
        <div role="alert" className="space-y-2 break-words rounded-2xl border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive-text">
          <p>{failure}</p>
          <Button variant="outline" size="sm" className="text-foreground" disabled={disabled} onClick={() => void load()}>
            Read the files again
          </Button>
          {Object.keys(draft.text).length > 0 && <p>This drops your changes to the instructions. Copy them first.</p>}
        </div>
      )}
      {config?.agents.length === 0 && <p className="py-10 text-center text-sm text-muted-foreground">Neither Claude Code nor Codex is found on this machine.</p>}

      {config && config.agents.length > 0 && (
        <>
          <div ref={buttons} role="group" aria-label="Agent" className="flex flex-wrap gap-2">
            {config.agents.map(({ harness }) => (
              <Button
                key={harness}
                variant="outline"
                aria-pressed={harness === chosen}
                className="h-12 flex-1 gap-2 px-6 aria-pressed:border-primary aria-pressed:bg-primary/15 sm:flex-none"
                onClick={() => (harness === chosen ? close() : onChoose(harness))}
              >
                {agentName(harness)}{' '}
                {hasDraft(config, draft, harness) && <span className="rounded-full border border-primary/50 bg-primary/10 px-1.5 text-[11px] leading-[1.125rem]">Edited</span>}
              </Button>
            ))}
          </div>
          {agent ? (
            <fieldset key={agent.harness} disabled={disabled} className="min-w-0">
              <OneAgent agent={agent} config={config} draft={draft} onDraft={setDraft} onClose={close} />
            </fieldset>
          ) : (
            <p className="px-1.5 text-sm text-muted-foreground">Choose an agent to see its settings.</p>
          )}
        </>
      )}
    </section>
  )
}
