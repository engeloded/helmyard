import type { useAgentHooks } from '@/hooks/useAgentHooks'
import { agentName } from '@/lib/agentNames'
import { AGENT_HOOKS } from '@/lib/config/sections'
import { AgentHooks } from './AgentHooks'

/** On the Settings page: whether the agents have their hooks, and what is to be done about them. */
export function HooksPanel({ hooks }: { hooks: ReturnType<typeof useAgentHooks> }) {
  const { items, failure } = hooks
  const well = (items ?? []).filter((item) => item.state === 'ok').map((item) => agentName(item.harness))
  return (
    <section id={AGENT_HOOKS} aria-label="Agent hooks" className="scroll-mt-32 md:scroll-mt-20">
      <h3 className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">Agent hooks</h3>
      <div className="glass space-y-3 rounded-[1.375rem] p-4 text-sm">
        {!items && !failure && <p className="animate-pulse text-muted-foreground">Looking at the hooks…</p>}
        {items?.length === 0 && <p className="text-muted-foreground">Neither Claude Code nor Codex is found on this machine.</p>}
        {well.length > 0 && <p>The hooks of {well.join(' and ')} are installed.</p>}
        <AgentHooks hooks={hooks} />
      </div>
    </section>
  )
}
