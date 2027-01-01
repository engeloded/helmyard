import { useId } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { createTask } from '@/api/client'
import type { Task, TaskBoard, TaskField, TaskMade } from '@/api/tasks'
import { useDialogAction } from '@/hooks/useDialogAction'
import { failureText } from '@/hooks/useTaskChanges'
import { isListed, offersOf } from '@/lib/tasks/fields'
import { fieldLook, labelLook } from '@/lib/tasks/look'
import { Entries } from './TaskFields'

/** What is filled in, by field. */
export type NewTask = Record<string, string[]>

const firstOf = (field: TaskField): string[] => {
  if (field.default) return [field.default]
  return field.kind === 'choice' && field.required && field.values.length > 0 ? [field.values[0]] : []
}

interface Props {
  board: TaskBoard
  tasks: Task[]
  /** Kept by the page, so that a slip beside the dialog loses nothing. */
  draft: NewTask
  onDraft: (draft: NewTask) => void
  title?: string
  onMade: (made: TaskMade) => void
  onClose: () => void
}

function NewField({ field, values, offers, onValues }: { field: TaskField; values: string[]; offers: string[]; onValues: (values: string[]) => void }) {
  const id = useId()
  const value = values[0] ?? ''
  const set = (next: string) => onValues(next === '' ? [] : [next])
  if (isListed(field)) {
    return (
      <div className="space-y-1">
        <p className={labelLook}>{field.name}</p>
        <Entries
          name={field.name}
          entries={values.map((entry) => ({ entry, label: entry }))}
          offers={offers}
          canEdit
          onAdd={(entry) => {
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
          {field.values.filter(Boolean).map((one) => (
            <option key={one} value={one}>
              {one}
            </option>
          ))}
        </select>
      ) : field.kind === 'text' ? (
        <textarea id={id} rows={6} required={field.required} className={fieldLook} value={value} onChange={(event) => set(event.target.value)} />
      ) : (
        <>
          <input id={id} required={field.required} list={`${id} values`} className={fieldLook} value={value} onChange={(event) => set(event.target.value)} />
          <datalist id={`${id} values`}>
            {offers.map((one) => (
              <option key={one} value={one} />
            ))}
          </datalist>
        </>
      )}
    </div>
  )
}

/** Asks for the fields that the board takes for a new ticket. */
export function NewTaskDialog({ board, tasks, draft, onDraft, title = 'New ticket', onMade, onClose }: Props) {
  const { pending, error, clearError, run, onOpenChange } = useDialogAction(onClose)
  const fields = board.fields.filter((field) => field.new)
  const valuesOf = (field: TaskField) => draft[field.id] ?? firstOf(field)
  const create = () =>
    run(async () => {
      const filled = fields.map((field) => [field.id, valuesOf(field).map((value) => (field.kind === 'text' ? value : value.trim())).filter(Boolean)] as const)
      try {
        onMade(await createTask(board.id, Object.fromEntries(filled.filter(([, values]) => values.length > 0))))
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
            void create()
          }}
        >
          {/* What is typed once it is sent would be in no ticket. */}
          <fieldset disabled={pending} className="min-w-0 space-y-3">
            {fields.map((field) => (
              <NewField
                key={field.id}
                field={field}
                values={valuesOf(field)}
                offers={field.kind === 'tickets' ? tasks.map((task) => task.key) : offersOf(board, field.id, tasks)}
                onValues={(values) => onDraft({ ...draft, [field.id]: values })}
              />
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
              <Button type="submit" className="min-tap-44" disabled={pending}>
                {pending ? 'Creating…' : 'Create'}
              </Button>
            </DialogFooter>
          </fieldset>
        </form>
      </DialogContent>
    </Dialog>
  )
}
