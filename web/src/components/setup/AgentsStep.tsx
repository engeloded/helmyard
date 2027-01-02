import { Fragment, useEffect, useState } from 'react'
import { getAgentVersions } from '@/api/client'
import { Check, Plus, X } from 'lucide-react'
import type { SetupInfo, SetupSettings } from '@/api/setup'
import type { AgentVersion, ConfigField, Harness } from '@/api/types'
import { Control } from '@/components/settings/controls'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import { agentName } from '@/lib/agentNames'
import { wordOf } from '@/lib/config/words'
import { newerText } from '@/lib/versionText'
import { isWrapperEmpty, type Draft } from '@/lib/setupText'
import { CodexUpdates } from './CodexUpdates'
import { SetupField } from './SetupField'

interface Props {
  info: SetupInfo
  settings: SetupSettings
  fields: ConfigField[]
  draft: Draft
  onChange: (next: Draft) => void
}

/** The agents on this machine, one more through a wrapper, and which one is the default. */
export function AgentsStep({ info, settings, fields, draft, onChange }: Props) {
  const { wrapper } = draft
  const setWrapper = (change: Partial<NonNullable<Draft['wrapper']>>) => onChange({ ...draft, wrapper: { ...wrapper!, ...change } })
  // While a new name is typed it can be that of another agent, so the choice is not kept as a name.
  const setDefault = (name: string) => {
    if (wrapper && name === wrapper.name && !settings.agents.some((agent) => agent.name === name)) setWrapper({ isDefault: true })
    else onChange({ ...draft, defaultAgent: name, wrapper: wrapper && { ...wrapper, isDefault: false } })
  }
  const [versions, setVersions] = useState<AgentVersion[]>([])
  useEffect(() => {
    let left = false
    void Promise.resolve()
      .then(() => getAgentVersions())
      .then(
        (all) => !left && setVersions(all),
        () => {}, // only a note
      )
    return () => {
      left = true
    }
  }, [])
  const names = [...settings.agents.map((agent) => agent.name), ...(wrapper?.name ? [wrapper.name] : [])]
  return (
    <div className="space-y-5">
      <ul className="space-y-2">
        {info.agents.map(({ harness, program }) => (
          <li key={harness} className="flex items-start gap-2">
            {program ? <Check aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-primary" /> : <X aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />}
            <span className="min-w-0">
              <span className="font-medium max-md:block">{agentName(harness)}</span>{' '}
              <span className="break-words text-muted-foreground">{program ? <Path path={program} /> : 'is not found. Install it, then open this page again.'}</span>
              {versions.filter((v) => v.newer && v.harness === harness).slice(0, 1).map((v) => (
                <span key={v.program} className="block text-warning-foreground">{newerText(v)}</span>
              ))}
            </span>
          </li>
        ))}
      </ul>
      {wrapper ? (
        <div role="group" aria-label="Wrapper" className="space-y-3 rounded-2xl border border-input p-3.5">
          <label className="block space-y-1">
            <span className="font-medium">Name</span>
            <input className={inputClass} aria-label="Name" placeholder="work" value={wrapper.name} spellCheck={false} autoCapitalize="none" autoComplete="off" onChange={(e) => setWrapper({ name: e.target.value.trim() })} />
          </label>
          <label className="block space-y-1">
            <span className="font-medium">It starts</span>
            <select className={inputClass} value={wrapper.harness} onChange={(e) => setWrapper({ harness: e.target.value as Harness })}>
              <option value="claude">{wordOf('claude')}</option>
              <option value="codex">{wordOf('codex')}</option>
            </select>
          </label>
          <div className="space-y-1">
            <label htmlFor="setup-wrapper-command" className="font-medium">
              Command
            </label>
            <p id="setup-wrapper-about" className="text-muted-foreground">
              As you would type it in a terminal. Never put a secret here.
            </p>
            <Control
              id="setup-wrapper-command"
              describedBy="setup-wrapper-about"
              field={{ path: 'agents.*.command', type: 'command', description: '' }}
              value={wrapper.command}
              onSet={(next) => setWrapper({ command: typeof next === 'string' ? next : Array.isArray(next) ? next.map(String) : [] })}
            />
          </div>
          {isWrapperEmpty(draft) && <p className="text-muted-foreground">Fill in the name and the command to go on, or leave the wrapper out.</p>}
          <Button variant="ghost" size="sm" onClick={() => onChange({ ...draft, wrapper: null })}>
            Leave the wrapper out
          </Button>
        </div>
      ) : (
        <div className="space-y-1">
          <p className="text-muted-foreground">Do you start an agent through a script or a tool of your own? Add it under its own name.</p>
          <Button variant="outline" size="sm" className="gap-1" onClick={() => onChange({ ...draft, wrapper: { name: '', harness: 'claude', command: [], isDefault: false } })}>
            <Plus aria-hidden="true" className="h-4 w-4" />
            Add a wrapper
          </Button>
        </div>
      )}
      <SetupField fields={fields} path="default_agent" value={wrapper?.isDefault ? wrapper.name : draft.defaultAgent} choices={names} onSet={(next) => setDefault(typeof next === 'string' ? next : settings.default_agent)} />
      {info.agents.some(({ harness, program }) => harness === 'codex' && program) && (
        <CodexUpdates skips={draft.codexSkipsUpdates} onChange={(codexSkipsUpdates) => onChange({ ...draft, codexSkipsUpdates })} />
      )}
    </div>
  )
}

/** A long path goes to the next line after a slash, so that its names stay whole. */
function Path({ path }: { path: string }) {
  return path.split('/').map((part, i) => (
    <Fragment key={i}>
      {i > 0 && <>/<wbr /></>}
      {part}
    </Fragment>
  ))
}
