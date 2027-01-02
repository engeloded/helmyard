import { useState } from 'react'
import { Plus, Trash2, Undo2 } from 'lucide-react'
import type { AgentSettings, McpChange } from '@/api/agentConfig'
import type { Harness } from '@/api/types'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Segmented } from '@/components/ui/segmented'
import { agentName } from '@/lib/agentNames'
import { withServer, type AgentDraft } from '@/lib/agentDraft'
import { cn } from '@/lib/utils'
import { Tip } from '@/components/ui/tip'

interface Props {
  /** The one agent that they are of. */
  agent: AgentSettings
  draft: AgentDraft
  onDraft: (draft: AgentDraft) => void
}

const changeOf = (draft: AgentDraft, harness: Harness, name: string) => draft.mcp[harness]?.find((one) => one.name === name)

/** One agent's part of a server: whether it is on, and out with it. */
function OfAgent({ agent, name, draft, onDraft }: { agent: AgentSettings; name: string; draft: AgentDraft; onDraft: Props['onDraft'] }) {
  const server = agent.mcp.find((one) => one.name === name)
  const change = changeOf(draft, agent.harness, name)
  const put = (next: McpChange | null) => onDraft(withServer(draft, agent.harness, name, next))
  if (!server && change?.do !== 'add') return null
  const who = agentName(agent.harness)
  if (change?.do === 'add' || change?.do === 'remove') {
    return (
      <div className="flex items-center gap-2 text-sm">
        <span className="min-w-0 flex-1 text-muted-foreground">
          {change.do === 'add' ? 'Will be added' : 'Will be removed'}
        </span>
        <Tip label={`Leave ${name} of ${who} as it was`}>
          <Button variant="ghost" size="sm" className="h-9 w-9 p-0" aria-label={`Leave ${name} of ${who} as it was`} onClick={() => put(null)}>
            <Undo2 aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </div>
    )
  }
  const isOn = change ? change.do === 'on' : server!.on
  return (
    <div className="flex flex-wrap items-center gap-x-2 text-sm">
      <label className="inline-flex min-tap-44 min-w-0 flex-1 items-center gap-2">
        <Checkbox
          checked={isOn}
          disabled={server!.fixed || server!.blocked}
          aria-label={`${name} in ${who}`}
          onCheckedChange={(on) => put((on === true) === server!.on ? null : { name, do: on === true ? 'on' : 'off' })}
        />
        <span className="truncate font-mono text-xs text-muted-foreground">{server!.target}</span>
      </label>
      {server!.fixed ? (
        <span className="text-xs text-muted-foreground">only in the file</span>
      ) : (
        <Tip label={`Remove ${name} from ${who}`}>
          <Button variant="ghost" size="sm" className="h-9 w-9 p-0" aria-label={`Remove ${name} from ${who}`} onClick={() => put({ name, do: 'remove' })}>
            <Trash2 aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      )}
      {server!.note && <p className="basis-full text-xs text-muted-foreground">{server!.note}</p>}
    </div>
  )
}

const EMPTY = { name: '', kind: 'url' as 'url' | 'command', target: '', variable: '' }

function AddServer({ taken, onAdd }: { taken: string[]; onAdd: (change: McpChange) => void }) {
  const [form, setForm] = useState(EMPTY)
  const words = form.target.split('\n').map((line) => line.trim()).filter(Boolean)
  const isTaken = taken.includes(form.name)
  const isReady = form.name !== '' && words.length > 0 && !isTaken
  const input = (label: string, key: 'name' | 'variable', placeholder: string) => (
    <label className="block min-w-0 flex-1 space-y-1 text-xs text-muted-foreground">
      {label}
      <input className={inputClass} value={form[key]} placeholder={placeholder} onChange={(e) => setForm({ ...form, [key]: e.target.value.trim() })} autoCapitalize="none" autoComplete="off" spellCheck={false} />
    </label>
  )
  return (
    <form
      className="space-y-3 py-4"
      onSubmit={(event) => {
        event.preventDefault()
        if (!isReady) return
        onAdd({ name: form.name, do: 'add', ...(form.kind === 'url' ? { url: words[0] } : { command: words }), ...(form.variable && { variable: form.variable }) })
        setForm(EMPTY)
      }}
    >
      <h5 className="text-sm font-medium">Add a server</h5>
      <Segmented
        aria-label="Reached by"
        options={[{ value: 'url', label: 'An address' }, { value: 'command', label: 'A command' }]}
        value={form.kind}
        onChange={(kind) => setForm({ ...form, kind: kind as 'url' | 'command', target: '' })}
      />
      <div className="flex flex-col gap-3 sm:flex-row">
        {input('Name', 'name', 'docs')}
        {input('Variable that holds its key, if it needs one', 'variable', 'DOCS_API_KEY')}
      </div>
      <label className="block space-y-1 text-xs text-muted-foreground">
        {form.kind === 'url' ? 'Address' : 'Command, one word on each line'}
        <textarea
          className={cn(inputClass, 'font-mono md:text-[13px]')}
          rows={form.kind === 'url' ? 1 : 3}
          value={form.target}
          placeholder={form.kind === 'url' ? 'https://mcp.example.com/mcp' : 'npx\n-y\n@example/server'}
          onChange={(e) => setForm({ ...form, target: e.target.value })}
          autoCapitalize="none"
          spellCheck={false}
        />
      </label>
      <div className="flex flex-wrap items-center gap-3">
        <p className="min-w-0 flex-1 basis-52 text-xs text-muted-foreground">Name the variable, never the key itself. The agent takes it from its environment.</p>
        <Button type="submit" variant="outline" className="gap-1.5" disabled={!isReady}>
          <Plus aria-hidden="true" className="h-4 w-4" />
          Add server
        </Button>
      </div>
      {isTaken && <p className="text-sm text-destructive-text">There is a server of that name.</p>}
    </form>
  )
}

/** The MCP servers that one agent has for all projects. */
export function McpServers({ agent, draft, onDraft }: Props) {
  const names = [...new Set([...agent.mcp.map((server) => server.name), ...(draft.mcp[agent.harness] ?? []).map((change) => change.name)])].sort()
  return (
    <section aria-label="MCP servers">
      <h4 className="mb-2 px-1.5 text-sm font-semibold">MCP servers</h4>
      <div className="glass divide-y divide-border rounded-[1.375rem] px-4">
        {names.length === 0 && <p className="py-4 text-sm text-muted-foreground">There are none for all projects. Those of a single project are not listed here.</p>}
        {names.map((name) => (
          <div key={name} className="grid items-center gap-x-6 gap-y-1 py-2.5 lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]" data-server={name}>
            <p className="break-all text-sm font-medium">{name}</p>
            <OfAgent agent={agent} name={name} draft={draft} onDraft={onDraft} />
          </div>
        ))}
        <AddServer taken={names} onAdd={(change) => onDraft(withServer(draft, agent.harness, change.name, change))} />
      </div>
    </section>
  )
}
