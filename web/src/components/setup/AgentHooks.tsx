import type { HookStatus } from '@/api/setup'
import { Button } from '@/components/ui/button'
import type { useAgentHooks } from '@/hooks/useAgentHooks'
import { agentName } from '@/lib/agentNames'

const Code = ({ children }: { children: string }) => (
  <code className="block break-all rounded-lg bg-muted px-3 py-2 font-mono text-[13px]">{children}</code>
)

function Plan({ items }: { items: HookStatus[] }) {
  return items.map((item) => (
    <div key={item.harness} className="space-y-1.5">
      <p className="break-words text-muted-foreground">
        {agentName(item.harness)}, in <span className="break-all font-mono text-[13px]">{item.path}</span>
      </p>
      {item.plan.map((line) => (
        <Code key={line}>{line}</Code>
      ))}
    </div>
  ))
}

/** The hooks that are missing or not approved, with exactly what a button would do. It shows
 *  nothing when all is well. */
export function AgentHooks({ hooks }: { hooks: ReturnType<typeof useAgentHooks> }) {
  const { items, failure, busy, install, approve } = hooks
  const of = (state: HookStatus['state']) => (items ?? []).filter((item) => item.state === state)
  const missing = of('missing')
  const unapproved = of('unapproved')
  const byHand = (items ?? []).filter((item) => ['off', 'unknown', 'broken'].includes(item.state))
  return (
    <div className="space-y-4 text-sm">
      {failure && (
        <p role="alert" className="break-words text-destructive-text">
          {failure}
        </p>
      )}
      {missing.length > 0 && (
        <div className="space-y-3">
          <p>
            Without hooks, SessionBay cannot tell when {missing.map((item) => agentName(item.harness)).join(' or ')} needs you. Each agent would run these commands by itself. Other hooks in the files stay as they are, and a
            copy of each file is kept beside it.
          </p>
          <Plan items={missing} />
          <Button onClick={() => void install()} disabled={busy}>
            {busy ? 'Working…' : 'Install hooks'}
          </Button>
        </div>
      )}
      {unapproved.length > 0 && (
        <div className="space-y-3">
          <p>Codex runs a hook only after you approve it. This approves the hooks of SessionBay, and no others.</p>
          <Plan items={unapproved} />
          <Button onClick={() => void approve()} disabled={busy}>
            {busy ? 'Working…' : 'Approve in Codex'}
          </Button>
        </div>
      )}
      {byHand.map((item) => (
        <div key={item.harness} className="space-y-1.5">
          <p className="break-words">
            {item.state === 'off' && 'The hooks of SessionBay are turned off in Codex.'}
            {item.state === 'unknown' && 'The hooks are installed, but it is not known whether Codex approved them.'}
            {item.state === 'broken' && `The hooks of ${agentName(item.harness)} cannot be installed from here.`}
            {item.why && item.state !== 'off' && <span className="text-muted-foreground"> {item.why}</span>}
          </p>
          <p className="break-words text-muted-foreground">
            {item.state === 'broken' ? 'Repair the file on the machine that runs SessionBay, then come back: ' : 'On the machine that runs SessionBay, start Codex and type '}
            <code className="break-all font-mono text-foreground">{item.state === 'broken' ? item.path : '/hooks'}</code>.
          </p>
        </div>
      ))}
    </div>
  )
}
