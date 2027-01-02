import type { ConfigField } from '@/api/types'
import { Control } from '@/components/settings/controls'
import type { Value } from '@/lib/config/configText'
import { labelOf } from '@/lib/config/formPlan'

interface Props {
  fields: ConfigField[]
  path: string
  value: Value
  choices?: string[]
  /** Where the same setting is there more than once. */
  id?: string
  /** In place of the words of the Settings. */
  about?: string
  /** undefined goes back to the default. */
  onSet: (value: Value | undefined) => void
}

/** One setting, with the control and the words that the Settings have for it. */
export function SetupField({ fields, path, value, choices, about, id: own, onSet }: Props) {
  const field = fields.find((one) => one.path === path)
  if (!field) return null
  const id = own ?? `setup-${path}`
  return (
    <div className={field.type === 'flag' ? 'flex items-start justify-between gap-3' : 'space-y-1.5'}>
      <div className="min-w-0 space-y-0.5">
        <label id={`${id}-label`} htmlFor={id} className="font-medium">
          {labelOf(path)}
        </label>
        <p id={`${id}-about`} className="text-muted-foreground">
          {about ?? field.description}
        </p>
      </div>
      <Control id={id} describedBy={`${id}-about`} field={field} value={value} choices={choices} isSaved onSet={(next) => onSet(next ?? (field.default as Value | undefined))} />
    </div>
  )
}
