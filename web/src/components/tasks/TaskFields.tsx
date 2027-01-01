import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Pencil, Plus, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import type { TaskChange, TaskDetail, TaskField } from '@/api/tasks'
import type { SaveTask } from '@/hooks/useTaskChanges'
import { editedValue, setTo, shownValue, shownValues } from '@/lib/tasks/fields'
import { fieldLook, labelLook } from '@/lib/tasks/look'
import { cn } from '@/lib/utils'

interface EditProps {
  task: TaskDetail
  field: TaskField
  canEdit: boolean
  save: SaveTask
}

/** Runs one change of a field and keeps why it failed. */
export function useFieldSave(save: SaveTask, before = '') {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(before)
  /** Says why it failed, "" when the field is done with. */
  const attempt = async (change: TaskChange) => {
    setBusy(true)
    setError('')
    const saved = await save(change)
    setBusy(false)
    // What the user decided not to write needs no field any more.
    const failed = saved.done || saved.kept ? '' : saved.error
    setError(failed)
    return failed
  }
  const run = async (change: TaskChange) => (await attempt(change)) === ''
  return { busy, attempt, error, run, clear: () => setError('') }
}

const Problem = ({ text }: { text: string }) =>
  text ? (
    <p role="alert" className="break-words text-xs text-destructive-text">
      {text}
    </p>
  ) : null

const Row = ({ label, id, children }: { label: string; id?: string; children: ReactNode }) => (
  <div className="min-w-0 space-y-1">
    {id ? (
      <label htmlFor={id} className={labelLook}>
        {label}
      </label>
    ) : (
      <p className={labelLook}>{label}</p>
    )}
    {children}
  </div>
)

function ChoiceField({ task, field, canEdit, save, options }: EditProps & { options: string[] }) {
  const id = useId()
  const { busy, error, run } = useFieldSave(save)
  const value = shownValue(task, field.id)
  if (!canEdit) return <Row label={field.name}><p className="py-1 text-sm">{value}</p></Row>
  return (
    <Row label={field.name} id={id}>
      <select id={id} data-task-field={field.id} className={fieldLook} value={value} disabled={busy} onChange={(event) => void run(setTo(task, field.id, event.target.value))}>
        {!options.includes(value) && <option value={value}>{value || 'None'}</option>}
        {!field.required && value !== '' && !options.includes('') && field.id !== 'status' && <option value="">None</option>}
        {options.map((option) => (
          <option key={option} value={option}>
            {option || 'None'}
          </option>
        ))}
      </select>
      <Problem text={error} />
    </Row>
  )
}

/** A line being written: the change as it stood when that began, and why it was not saved. */
export interface LineDraft {
  change: TaskChange
  text: string
  error: string
}

/** Keeps the lines of one ticket by field, also while another ticket is open. */
export interface LineKeeper {
  get: (field: string) => LineDraft | undefined
  set: (field: string, draft: LineDraft | null) => void
}

interface LineProps extends EditProps {
  lines: LineKeeper
  /** How it looks while it is only read. */
  shown: (value: string) => ReactNode
  /** Goes up when a key asks to edit it. */
  asked?: number
}

/** A line that turns into a field. Enter or leaving it saves, Escape takes it back. After a failure
 *  only Enter saves: it can have happened, or fail again in the same way. */
export function LineEdit({ task, field, canEdit, save, lines, shown, asked = 0 }: LineProps) {
  const [kept] = useState(() => lines.get(field.id))
  const { busy, error, attempt, clear } = useFieldSave(save, kept?.error)
  // The change as it stood when the editing began: only so is it noticed if somebody else was faster.
  const [begun, setBegun] = useState<TaskChange | null>(kept?.change ?? null)
  const [text, setText] = useState(kept?.text ?? '')
  const saving = useRef(false)
  const values = useId()
  const begin = () => {
    if (begun) return
    clear()
    setText(editedValue(task, field.id))
    setBegun(setTo(task, field.id, ''))
  }
  const beginRef = useRef(begin)
  beginRef.current = begin
  useEffect(() => {
    if (asked > 0 && canEdit) beginRef.current()
  }, [asked, canEdit])

  const end = () => {
    lines.set(field.id, null)
    setBegun(null)
    clear()
  }
  const finish = async (isDeliberate: boolean) => {
    if (!begun || saving.current || (error && !isDeliberate)) return
    const to = text.trim()
    if (to === editedValue(task, field.id).trim()) return end()
    saving.current = true
    // The ticket can be left meanwhile, so what became of it is kept first.
    const failed = await attempt({ ...begun, to })
    saving.current = false
    if (failed) lines.set(field.id, { change: begun, text, error: failed })
    else end()
  }
  if (!begun) {
    return (
      <div className="flex min-w-0 items-start gap-1">
        <div className="min-w-0 flex-1">{shown(shownValue(task, field.id))}</div>
        {canEdit && (
          <Tip label={`Edit ${field.name.toLowerCase()}`}>
            <Button variant="ghost" size="sm" className="min-tap-44 h-8 w-8 shrink-0 p-0" aria-label={`Edit ${field.name.toLowerCase()}`} onClick={begin}>
              <Pencil aria-hidden="true" className="h-3.5 w-3.5" />
            </Button>
          </Tip>
        )}
      </div>
    )
  }
  return (
    <div className="space-y-1">
      <input
        autoFocus={!kept}
        aria-label={field.name}
        className={fieldLook}
        list={field.values.length > 0 ? values : undefined}
        value={text}
        readOnly={busy}
        onChange={(event) => {
          setText(event.target.value)
          lines.set(field.id, { change: begun, text: event.target.value, error })
        }}
        onBlur={() => void finish(false)}
        onKeyDown={(event) => {
          if (event.key === 'Enter' && !event.nativeEvent.isComposing) void finish(true)
          if (event.key === 'Escape' && !saving.current) {
            event.preventDefault()
            end()
          }
        }}
      />
      {field.values.length > 0 && <Offers id={values} values={field.values} />}
      <Problem text={error && `${error} Press Enter to try again, or Escape to leave it.`} />
    </div>
  )
}

const Offers = ({ id, values }: { id: string; values: string[] }) => (
  <datalist id={id}>
    {values.map((value) => (
      <option key={value} value={value} />
    ))}
  </datalist>
)

interface EntriesProps {
  name: string
  entries: { entry: string; label: string }[]
  offers: string[]
  canEdit: boolean
  busy?: boolean
  onAdd: (value: string) => Promise<boolean> | boolean
  onRemove: (entry: string) => void
  /** Draws an entry as more than its name, such as a link. */
  draw?: (entry: string, label: string) => ReactNode
}

/** Entries to add and take away one by one. */
export function Entries({ name, entries, offers, canEdit, busy, onAdd, onRemove, draw }: EntriesProps) {
  const [text, setText] = useState('')
  const id = useId()
  const add = async () => {
    const value = text.trim()
    if (value && (await onAdd(value))) setText('')
  }
  return (
    <div className="space-y-1.5">
      {entries.length > 0 && (
        <ul className="flex flex-wrap gap-1.5">
          {entries.map(({ entry, label }) => (
            <li key={entry} className="inline-flex min-w-0 max-w-full items-center rounded-full bg-muted pl-2.5 text-xs">
              <span className={cn('min-w-0 break-words py-1', !canEdit && 'pr-2.5')}>{draw?.(entry, label) ?? label}</span>
              {canEdit && (
                <Tip label="Remove">
                  <button
                    type="button"
                    disabled={busy}
                    aria-label={`Remove ${label} from ${name.toLowerCase()}`}
                    className="min-tap-44 inline-flex items-center justify-center rounded-full p-1.5 text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
                    onClick={() => onRemove(entry)}
                  >
                    <X aria-hidden="true" className="h-3 w-3" />
                  </button>
                </Tip>
              )}
            </li>
          ))}
        </ul>
      )}
      {canEdit && (
        <div className="flex gap-1.5">
          <input
            aria-label={`Add to ${name.toLowerCase()}`}
            className={fieldLook}
            list={id}
            value={text}
            disabled={busy}
            onChange={(event) => setText(event.target.value)}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' || event.nativeEvent.isComposing) return
              // Inside a form it would send the form.
              event.preventDefault()
              void add()
            }}
          />
          <Offers id={id} values={offers.filter((offer) => !entries.some(({ entry }) => entry === offer))} />
          <Tip label="Add">
            <Button type="button" variant="outline" className="min-tap-44 h-auto shrink-0 px-3" disabled={busy || !text.trim()} aria-label={`Add to ${name.toLowerCase()} now`} onClick={() => void add()}>
              <Plus aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        </div>
      )}
    </div>
  )
}

function ListField({ task, field, canEdit, save, offers, draw }: EditProps & { offers: string[]; draw?: EntriesProps['draw'] }) {
  const { busy, error, run } = useFieldSave(save)
  return (
    <Row label={field.name}>
      <Entries
        name={field.name}
        entries={shownValues(task, field.id)}
        offers={offers}
        canEdit={canEdit}
        busy={busy}
        onAdd={(add) => run({ key: task.key, field: field.id, add })}
        onRemove={(remove) => void run({ key: task.key, field: field.id, remove })}
        draw={draw}
      />
      <Problem text={error} />
    </Row>
  )
}

/** One field of the open ticket. An empty one that cannot be changed is left out. */
export function FieldEdit({ offers, draw, lines, ...props }: EditProps & { lines: LineKeeper; offers: string[]; draw?: EntriesProps['draw'] }) {
  const { task, field, canEdit } = props
  if (field.kind === 'list' || field.kind === 'tickets') {
    if (!canEdit && shownValues(task, field.id).length === 0) return null
    return <ListField {...props} offers={offers} draw={draw} />
  }
  if (!canEdit && !shownValue(task, field.id)) return null
  if (field.kind === 'choice') return <ChoiceField {...props} options={field.id === 'status' ? task.moves.map((move) => move.name) : field.values} />
  return (
    <Row label={field.name}>
      <LineEdit {...props} lines={lines} shown={(value) => <p className="break-words py-1 text-sm">{value || <span className="text-muted-foreground">None</span>}</p>} />
    </Row>
  )
}
