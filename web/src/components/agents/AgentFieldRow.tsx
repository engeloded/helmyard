import { useId } from 'react'
import type { AgentChoice, AgentField, AgentSettings, AgentValue } from '@/api/agentConfig'
import { ModelSelect } from '@/components/ModelSelect'
import { inputClass } from '@/components/settings/inputClass'
import { Switch } from '@/components/ui/switch'
import { agentName } from '@/lib/agentNames'
import { choicesOf, defaultModel, valueOf, withValue, type AgentDraft } from '@/lib/agentDraft'
import { cn } from '@/lib/utils'

interface ControlProps {
  label: string
  describedBy: string
  kind: AgentField['kind']
  value: AgentValue | null
  choices: AgentChoice[]
  byDefault?: string
  onSet: (value: AgentValue | null) => void
}

const plainInput = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

function TypedControl({ label, describedBy, kind, value, onSet }: ControlProps) {
  return (
    <input
      aria-label={label}
      aria-describedby={describedBy}
      className={inputClass}
      value={value === null ? '' : String(value)}
      inputMode={kind === 'number' ? 'numeric' : undefined}
      placeholder="not set"
      onChange={(e) => {
        const text = kind === 'number' ? e.target.value.replace(/\D/g, '') : e.target.value
        onSet(text === '' ? null : kind === 'number' ? Number(text) : text)
      }}
      {...plainInput}
    />
  )
}

function ListControl({ label, describedBy, kind, value, choices, byDefault, onSet }: ControlProps) {
  const now = value === null ? '' : String(value)
  const none = byDefault ? `Default (${byDefault})` : 'Default'
  if (kind === 'model') return <ModelSelect label={label} describedBy={describedBy} className={inputClass} value={now} none={none} models={choices} onSet={(next) => onSet(next || null)} />
  return (
    <select
      aria-label={label}
      aria-describedby={describedBy}
      className={inputClass}
      value={now}
      onChange={(e) => {
        const next = e.target.value
        onSet(next === '' ? null : kind === 'flag' ? next === 'true' : next)
      }}
    >
      <option value="">{none}</option>
      {now !== '' && !choices.some((choice) => choice.value === now) && <option value={now}>{now}</option>}
      {choices.map((choice) => (
        <option key={choice.value} value={choice.value}>
          {choice.label}
        </option>
      ))}
    </select>
  )
}

interface RowProps {
  field: AgentField
  agent: AgentSettings
  draft: AgentDraft
  onDraft: (draft: AgentDraft) => void
}

/** One setting of one agent. */
export function AgentFieldRow({ field, agent, draft, onDraft }: RowProps) {
  const about = useId()
  const spec = field.agents[agent.harness]
  if (!spec) return null
  const value = valueOf(agent, field, draft)
  const choices = choicesOf(agent, field, draft)
  const byHand = agent.by_hand[field.id]
  const put = (next: AgentValue | null) => onDraft(withValue(draft, agent, field, next))
  const label = `${field.label}, ${agentName(agent.harness)}`
  // On and off come as a flag, or as two choices in words.
  const isSwitch = (spec.default === 'on' || spec.default === 'off') && (field.kind === 'flag' || choices.map((choice) => choice.value).sort().join() === 'false,true')
  const isOn = value === null ? spec.default === 'on' : String(value) === 'true'
  const flip = (next: boolean) => {
    const saved = agent.values[field.id]
    if (saved !== undefined && String(saved) === String(next)) put(saved)
    else put(next === (spec.default === 'on') ? null : field.kind === 'flag' ? next : String(next))
  }
  const control = { label, describedBy: about, kind: field.kind, value, choices, byDefault: spec.default ?? (field.id === 'model' ? defaultModel(agent) : undefined), onSet: put }
  return (
    <div className={cn('grid gap-x-6 gap-y-2 py-4', isSwitch && !byHand ? 'grid-cols-[minmax(0,1fr)_auto] items-center' : 'lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]')} data-field={field.id}>
      <div className="space-y-0.5" title={spec.key}>
        <p className="text-sm font-medium">{field.label}</p>
        <p id={about} className="text-xs text-muted-foreground">
          {field.about}
          {spec.note && ` ${spec.note}`}
        </p>
      </div>
      <div className="min-w-0">
        {byHand ? (
          <p className="text-sm text-muted-foreground">{byHand}</p>
        ) : isSwitch ? (
          <Switch aria-label={label} aria-describedby={about} checked={isOn} onChange={flip} />
        ) : field.kind === 'text' || field.kind === 'number' ? (
          <TypedControl {...control} />
        ) : (
          <ListControl {...control} />
        )}
      </div>
    </div>
  )
}
