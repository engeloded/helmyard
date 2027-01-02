import { Lock } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/segmented'
import { inputClass } from '@/components/settings/inputClass'
import type { SettingsFault } from '@/api/tasks'
import { CARDS, isAt, isObject, keptIn, settingAt, type Json, type JsonObject, type SettingField } from '@/lib/tasks/boardSettings'
import { cn } from '@/lib/utils'
import { AxesField } from './AxesField'
import { CommandInput, JsonInput, LinesInput, plainInput, type InputProps } from './inputs'

interface Props {
  name: string
  settings: JsonObject
  /** The keys that cannot be changed now, with the reason. */
  fixed: Record<string, string>
  fault: SettingsFault | null
  onSet: (path: string, next: Json | undefined) => void
  /** Hears of a text that cannot be taken over yet, and null once it can. */
  onBroken: (path: string, text: string | null) => void
}

export const fieldId = (path: string) => `setting-${path}`

const textOf = (value: Json | undefined) => (value === undefined || value === null ? '' : typeof value === 'object' ? JSON.stringify(value) : String(value))
/** What is no whole number goes to the daemon as it is, which says so. */
const numberOf = (text: string): Json | undefined => (text.trim() === '' ? undefined : /^-?\d{1,15}$/.test(text.trim()) ? Number(text) : text)

function Input({ field, fault, onBroken, ...props }: InputProps & { field: SettingField; fault: SettingsFault | null; onBroken: (text: string | null) => void }) {
  const { value, onSet, ...rest } = props
  switch (field.kind) {
    case 'lines':
      return <LinesInput {...props} />
    case 'command':
      return <CommandInput {...props} onBroken={onBroken} />
    case 'json':
      return <JsonInput {...props} onBroken={onBroken} />
    case 'axes':
      return <AxesField id={props.id} value={value} faultKey={fault?.key} faultId={`${props.id}-wrong`} onSet={onSet} />
    case 'choice':
      return <Segmented id={rest.id} aria-labelledby={`${rest.id}-label`} aria-describedby={rest['aria-describedby']} options={field.choices ?? []} value={textOf(value) || (field.fallback ?? '')} onChange={onSet} />
    default:
      return (
        <input
          className={inputClass}
          inputMode={field.kind === 'number' ? 'numeric' : undefined}
          value={textOf(value)}
          placeholder={field.fallback ?? 'not set'}
          onChange={(event) => onSet(field.kind === 'number' ? numberOf(event.target.value) : event.target.value || undefined)}
          {...plainInput}
          {...rest}
        />
      )
  }
}

function Row({ field, settings, fixed, fault, onSet, onBroken }: Omit<Props, 'name'> & { field: SettingField }) {
  const id = fieldId(field.path)
  const value = settingAt(settings, field.path)
  const why = fixed[field.path]
  const wrong = fault && isAt(fault.key, field.path) ? fault : null
  const about = `${id}-about`
  const shown = textOf(value) || field.fallback || 'not set'
  return (
    <div className={cn('grid scroll-mt-32 gap-x-6 gap-y-2 py-4 md:scroll-mt-24', field.kind !== 'axes' && 'lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]')}>
      <div className="space-y-0.5">
        <label id={`${id}-label`} htmlFor={id} className="text-sm font-medium">
          {field.label}
        </label>
        <p id={about} className="break-words text-xs text-muted-foreground">
          {field.about}
          {why && ` Not changed here: ${why}.`}
        </p>
      </div>
      <div className="min-w-0 space-y-1">
        {why ? (
          <div className="relative">
            <input id={id} readOnly aria-describedby={about} className={cn(inputClass, 'border-dashed bg-transparent pr-9 text-muted-foreground')} value={field.choices?.find((one) => one.value === shown)?.label ?? shown} />
            <Lock aria-hidden="true" className="pointer-events-none absolute right-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          </div>
        ) : (
          <Input field={field} fault={wrong} id={id} aria-describedby={wrong ? `${about} ${id}-wrong` : about} aria-invalid={Boolean(wrong)} value={value} onSet={(next) => onSet(field.path, next)} onBroken={(text) => onBroken(field.path, text)} />
        )}
        {wrong && (
          <p id={`${id}-wrong`} className="break-words text-xs text-destructive-text">
            {wrong.key !== field.path && <code className="font-mono">{wrong.key}: </code>}
            {wrong.message}
          </p>
        )}
      </div>
    </div>
  )
}

/** Where the board is sent. That is only stopped here: to begin, the owner first looks at what is there. */
function Published({ name, settings, onSet }: Pick<Props, 'name' | 'settings' | 'onSet'>) {
  const publish = settings.publish
  if (keptIn(settings) === 'files') return <p className="py-4 text-sm text-muted-foreground">Tickets in files go wherever the project’s repository goes.</p>
  if (!isObject(publish)) {
    return (
      <p className="py-4 text-sm text-muted-foreground">
        Not published. To send every change to a private Git repository, run on the machine:{' '}
        <code className="break-all font-mono text-[13px] text-foreground">sessionbay taskctl project publish {name} --remote ADDRESS</code>
      </p>
    )
  }
  return (
    <div className="flex flex-wrap items-center gap-3 py-4 text-sm">
      <p className="min-w-0 flex-1 basis-64 break-words">
        Every change is sent to <code className="break-all font-mono text-[13px]">{textOf(publish.remote)}</code>, branch{' '}
        <code className="break-all font-mono text-[13px]">{textOf(publish.branch) || 'main'}</code>.
      </p>
      <Button type="button" id={fieldId('publish')} variant="outline" size="sm" className="min-tap-44" onClick={() => onSet('publish', undefined)}>
        Stop publishing
      </Button>
    </div>
  )
}

/** A field for each setting, in cards. */
export function BoardFields(props: Props) {
  const { settings } = props
  const kept = keptIn(settings)
  const cardLook = 'glass divide-y divide-border rounded-[1.375rem] px-4'
  const head = (title: string, about?: string) => (
    <div className="mb-2 px-1.5">
      <h2 className="text-sm font-semibold">{title}</h2>
      {about && <p className="text-xs text-muted-foreground">{about}</p>}
    </div>
  )
  return (
    <>
      {CARDS.map(({ title, about, fields }) => (
        <section key={title} aria-label={title}>
          {head(title, about)}
          <div className={cardLook}>
            {fields
              .filter(({ only }) => !only || only === kept)
              .map((field) => (
                <Row key={field.path} field={field} {...props} />
              ))}
          </div>
        </section>
      ))}
      <section aria-label="Published copy">
        {head('Published copy')}
        <div className={cardLook}>
          <Published {...props} />
        </div>
      </section>
    </>
  )
}
