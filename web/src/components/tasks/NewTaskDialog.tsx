import { useId } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { createTask } from '@/api/tasks'
import type { Task, TaskBoard, TaskField, TaskMade, TaskOption } from '@/api/tasks'
import { useDialogAction } from '@/hooks/useDialogAction'
import { failureText } from '@/hooks/useTaskChanges'
import { plural } from '@/lib/plural'
import { choicesOf, isEdited, isListed, labelOf, offersFor, valueOf, type Offer } from '@/lib/tasks/fields'
import { fieldLook, labelLook } from '@/lib/tasks/look'
import { Entries, Offers } from './TaskFields'

/** What is filled in, by field. */
export type NewTask = Record<string, string[]>

const firstOf = (field: TaskField): string[] => {
  if (field.default) return [field.default]
  const [first] = choicesOf(field)
  return field.kind === 'choice' && field.required && first ? [first.value] : []
}

/** What goes to the source for what is filled in. A line holds what was typed, which can be a label. */
const sent = (field: TaskField, value: string) => {
  if (field.kind === 'text') return value
  return field.kind === 'line' ? valueOf(field, value.trim()) : value.trim()
}

interface Props {
  board: TaskBoard
  tasks: Task[]
  /** Kept by the page, so that a slip beside the dialog loses nothing. */
  draft: NewTask
  onDraft: (draft: NewTask) => void
  title?: string
  /** The source's name, for what has to be set there. */
  source?: string
  onMade: (made: TaskMade) => void
  onClose: () => void
}

function NewField({ field, values, offers, onValues }: { field: TaskField; values: string[]; offers: Offer[]; onValues: (values: string[]) => void }) {
  const id = useId()
  const value = values[0] ?? ''
  const set = (next: string) => onValues(next === '' ? [] : [next])
  if (isListed(field)) {
    return (
      <div className="space-y-1">
        <p className={labelLook}>{field.name}</p>
        <Entries
          name={field.name}
          entries={values.map((entry) => ({ entry, label: labelOf(field, entry) }))}
          offers={field.options ? offers.filter((offer) => !values.some((entry) => labelOf(field, entry) === offer)) : offers}
          canEdit
          onAdd={(words) => {
            const entry = valueOf(field, words)
            onValues([...values.filter((one) => one !== entry), entry])
            return true
          }}
          onRemove={(entry) => onValues(values.filter((one) => one !== entry))}
        />
      </div>
    )
  }
  return (
    <div className="space-y-1">
      <label htmlFor={id} className={labelLook}>
        {field.name}
        {!field.required && field.kind !== 'choice' && ' (optional)'}
      </label>
      {field.kind === 'choice' ? (
        <select id={id} required={field.required} className={fieldLook} value={value} onChange={(event) => set(event.target.value)}>
          {!field.required && <option value="">None</option>}
          {choicesOf(field).filter(({ value }) => value !== '').map((one) => (
            <option key={one.value} value={one.value}>
              {one.label}
            </option>
          ))}
        </select>
      ) : field.kind === 'text' ? (
        <textarea id={id} rows={6} required={field.required} className={fieldLook} value={value} onChange={(event) => set(event.target.value)} />
      ) : (
        <>
          <input id={id} required={field.required} list={`${id}-values`} className={fieldLook} value={labelOf(field, value)} onChange={(event) => set(event.target.value)} />
          <Offers id={`${id}-values`} values={offers} />
        </>
      )}
    </div>
  )
}

/** Asks for the fields that the board takes for a new ticket. */
export function NewTaskDialog({ board, tasks, draft, onDraft, title = 'New ticket', source = 'its source', onMade, onClose }: Props) {
  const { pending, error, clearError, run, onOpenChange } = useDialogAction(onClose)
  const fields = board.fields.filter((field) => field.new && isEdited(field))
  // Without these the source refuses the ticket, and the page has no way to fill them in.
  const missing = board.fields.filter((field) => field.new && field.required && !isEdited(field))
  const valuesOf = (field: TaskField) => draft[field.id] ?? firstOf(field)
  const create = () =>
    run(async () => {
      const filled = fields.map((field) => [field.id, valuesOf(field).map((value) => sent(field, value)).filter(Boolean)] as const)
      try {
        onMade(await createTask(board, Object.fromEntries(filled.filter(([, values]) => values.length > 0))))
      } catch (failure) {
        throw new Error(failureText(failure), { cause: failure })
      }
    })
  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="scroll-pb-28">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>In {board.name}.</DialogDescription>
        </DialogHeader>
        <form
          onChange={clearError}
          onSubmit={(event) => {
            event.preventDefault()
            if (missing.length === 0) void create()
          }}
        >
          {/* What is typed once it is sent would be in no ticket. */}
          <fieldset disabled={pending} className="min-w-0 space-y-3">
            {fields.map((field) => (
              <NewField
                key={field.id}
                field={field}
                values={valuesOf(field)}
                offers={offersFor(board, field, tasks)}
                onValues={(values) => onDraft({ ...draft, [field.id]: values })}
              />
            ))}
            {missing.map((field) => (
              <p key={field.id} className="break-words text-sm">
                {field.name} has to be set in {source}.
              </p>
            ))}
            {error && (
              <p role="alert" className="break-words text-sm text-destructive-text">
                {error}
              </p>
            )}
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                className="min-tap-44"
                disabled={pending}
                onClick={() => {
                  onDraft({})
                  onClose()
                }}
              >
                Cancel
              </Button>
              <Button type="submit" className="min-tap-44" disabled={pending || missing.length > 0}>
                {pending ? 'Creating…' : 'Create'}
              </Button>
            </DialogFooter>
          </fieldset>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** The form for what will hold the selected tickets. Only a type that can hold them is there. */
export function GatherDialog({ board, holder, count, ...props }: Omit<Props, 'title'> & { holder: TaskOption; count: number }) {
  const fields = board.fields.map((field) => (field.id === 'type' ? { ...field, values: [holder.label], options: field.options && [holder], default: holder.value, required: true } : field))
  return <NewTaskDialog {...props} board={{ ...board, fields }} title={`New ${board.parent.toLowerCase()} of ${plural(count, 'ticket')}`} />
}
