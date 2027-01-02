import { useState } from 'react'
import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Tip } from '@/components/ui/tip'
import { inputClass } from '@/components/settings/inputClass'
import { isAt, isObject, withSetting, type Json, type JsonObject } from '@/lib/tasks/boardSettings'
import { LinesInput, plainInput } from './inputs'

const words = (value: Json | undefined) => (typeof value === 'string' ? value : '')

interface Wrong {
  /** The key that is refused, and the element that says why. */
  faultKey?: string
  faultId: string
}

function Axis({ axis, at, faultKey, faultId, onSet, onRemove }: Wrong & { axis: JsonObject; at: number; onSet: (next: JsonObject) => void; onRemove: () => void }) {
  // By its key in the file, so that what is refused can be gone to.
  const path = `labels.axes[${at}]`
  const idOf = (key: string) => `setting-${path}.${key}`
  const refused = (key: string) => (isAt(faultKey, `${path}.${key}`) ? { 'aria-invalid': true, 'aria-describedby': faultId } : { 'aria-describedby': undefined })
  const name = words(axis.name)
  const set = (key: string, value: Json | undefined) => onSet(withSetting(axis, key, value))
  const title = name || `Axis ${at + 1}`
  return (
    <li className="space-y-3 rounded-xl border border-border p-3" aria-label={title}>
      <div className="flex items-end gap-2">
        <div className="min-w-0 flex-1 space-y-1">
          <label htmlFor={idOf('name')} className="text-xs text-muted-foreground">
            Name
          </label>
          {/* Empty text stays, so that the daemon says what is missing. */}
          <input id={idOf('name')} {...refused('name')} className={inputClass} value={name} onChange={(event) => set('name', event.target.value)} {...plainInput} />
        </div>
        <Tip label={`Remove ${title}`}>
          <Button type="button" variant="ghost" size="sm" className="min-tap-44 h-9 w-9 p-0" aria-label={`Remove ${title}`} onClick={onRemove}>
            <Trash2 aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </div>
      <div className="space-y-1">
        <label htmlFor={idOf('values')} className="text-xs text-muted-foreground">
          Values, one on each line
        </label>
        <LinesInput id={idOf('values')} {...refused('values')} value={axis.values} onSet={(next) => set('values', next)} />
      </div>
      <div className="space-y-1">
        <label htmlFor={idOf('contract_key')} className="text-xs text-muted-foreground">
          Or the name of a list in the file with values
        </label>
        <input id={idOf('contract_key')} {...refused('contract_key')} className={inputClass} value={words(axis.contract_key)} onChange={(event) => set('contract_key', event.target.value || undefined)} {...plainInput} />
      </div>
      <div className="flex items-center justify-between gap-3">
        <label htmlFor={idOf('required')} className="text-sm">
          Every new ticket needs one
        </label>
        <Switch id={idOf('required')} aria-describedby={refused('required')['aria-describedby']} checked={axis.required === true} onChange={(next) => onSet(next ? { ...axis, required: true } : withSetting(withSetting(axis, 'required', undefined), 'fallback', undefined))} />
      </div>
      {(axis.required === true || axis.fallback !== undefined) && (
        <div className="space-y-1">
          <label htmlFor={idOf('fallback')} className="text-xs text-muted-foreground">
            Value for old tickets without one
          </label>
          <input id={idOf('fallback')} {...refused('fallback')} className={inputClass} value={words(axis.fallback)} onChange={(event) => set('fallback', event.target.value || undefined)} {...plainInput} />
        </div>
      )}
    </li>
  )
}

/** The axes of the labels, each with its values. */
export function AxesField({ id, value, faultKey, faultId, onSet }: Wrong & { id: string; value: Json | undefined; onSet: (next: Json | undefined) => void }) {
  const axes = Array.isArray(value) ? value : []
  // A name of its own for each row, so that removing one leaves what was typed in the others.
  const [keys, setKeys] = useState<number[]>([])
  const [next, setNext] = useState(0)
  const rows = axes.map((_, at) => keys[at] ?? -1 - at)
  const put = (list: Json[], named: number[]) => {
    setKeys(named)
    onSet(list.length > 0 ? list : undefined)
  }
  return (
    <div className="space-y-2">
      {axes.length > 0 && (
        <ul className="space-y-2">
          {axes.map((axis, at) =>
            isObject(axis) ? (
              <Axis
                key={rows[at]}
                axis={axis}
                at={at}
                faultKey={faultKey}
                faultId={faultId}
                onSet={(changed) => put(axes.map((one, i) => (i === at ? changed : one)), rows)}
                onRemove={() => put(axes.filter((_, i) => i !== at), rows.filter((_, i) => i !== at))}
              />
            ) : (
              <li key={rows[at]} className="text-sm text-muted-foreground">
                This one has to be corrected in the text below.
              </li>
            ),
          )}
        </ul>
      )}
      <Button
        type="button"
        id={id}
        aria-label="Add an axis"
        variant="outline"
        size="sm"
        className="min-tap-44 gap-1.5"
        onClick={() => {
          put([...axes, { name: '', values: [] }], [...rows, next])
          setNext(next + 1)
        }}
      >
        <Plus aria-hidden="true" className="h-4 w-4" />
        Add an axis
      </Button>
    </div>
  )
}
