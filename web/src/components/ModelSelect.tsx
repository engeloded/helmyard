import { useState } from 'react'
import { cn } from '@/lib/utils'

const OTHER = '\u0000other'
const plainInput = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

interface ModelSelectProps {
  id?: string
  label: string
  describedBy?: string
  className: string
  /** '' for the first entry. */
  value: string
  /** What the first entry says, which chooses no model. */
  none: string
  models: { value: string; label: string }[]
  /** Whether a model that is not listed can be typed. */
  canType?: boolean
  disabled?: boolean
  onSet: (value: string) => void
}

/** The models of an agent. Another one can be typed: its box comes under the list, which stays. */
export function ModelSelect({ id, label, describedBy, className, value, none, models, canType = true, disabled, onSet }: ModelSelectProps) {
  const isListed = value === '' || models.some((model) => model.value === value)
  const [picksOther, setPicksOther] = useState(false)
  /** What was set when the box was opened. It stays set until another model is typed. */
  const [before, setBefore] = useState<string | null>(null)
  const isOther = canType && (picksOther || !isListed)
  return (
    <div className="min-w-0 space-y-2">
      <select
        id={id}
        aria-label={label}
        aria-describedby={describedBy}
        className={className}
        value={isOther ? OTHER : value}
        disabled={disabled}
        onChange={(e) => {
          const next = e.target.value
          setPicksOther(next === OTHER)
          setBefore(next === OTHER ? value : null)
          if (next !== OTHER) onSet(next)
        }}
      >
        <option value="">{none}</option>
        {models.map((model) => (
          <option key={model.value} value={model.value}>
            {model.label}
          </option>
        ))}
        {canType && <option value={OTHER}>Another model…</option>}
      </select>
      {isOther && (
        <input
          aria-label={`${label}, full name`}
          className={cn(className, 'font-mono md:text-[13px]')}
          value={value === before ? '' : value}
          placeholder="the full name of a model"
          disabled={disabled}
          onChange={(e) => {
            setPicksOther(true)
            setBefore(null)
            onSet(e.target.value.trim())
          }}
          {...plainInput}
        />
      )}
    </div>
  )
}
