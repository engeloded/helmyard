import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Segmented } from '@/components/ui/segmented'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { Task, TaskBoard, TaskChange, TaskField, TaskOutcome } from '@/api/tasks'
import { useDialogAction } from '@/hooks/useDialogAction'
import { outcomeText } from '@/hooks/useTaskChanges'
import { plural } from '@/lib/plural'
import { bulkChanges, choicesOf, isBarred, isEdited, isListed, labelOf, MAX_CHANGES, meantBy, offersOf, valueOf } from '@/lib/tasks/fields'
import { fieldLook } from '@/lib/tasks/look'
import { useTyped } from '@/lib/tasks/origins'
import type { PlanWish } from './PlanDialogs'
import { Offers } from './TaskFields'

interface BulkProps {
  board: TaskBoard
  tasks: Task[]
  all: Task[]
  saveMany: (changes: TaskChange[], together: boolean) => Promise<TaskOutcome[]>
  /** Only those that were not changed stay selected. */
  onDone: (failed: string[]) => void
}

/** Says what a change of many does before it is made, and afterwards which were not. */
function BulkDialog({ field, board, tasks, all, saveMany, onDone, onClose }: BulkProps & { field: TaskField; onClose: () => void }) {
  const [how, setHow] = useState<'add' | 'remove'>('add')
  const [value, setValue] = useState('')
  const [picked, setPicked] = useState(false)
  // The selection shrinks to the failures afterwards; the dialog goes on about what it was opened for.
  const [chosen] = useState(tasks)
  const [told, setTold] = useState<{ outcomes: TaskOutcome[]; cannot: string[] } | null>(null)
  const { pending, error, run, clearError, onOpenChange } = useDialogAction(onClose)
  const listed = isListed(field)
  useTyped(() => (!told && field.kind !== 'choice' && value.trim() ? [{ label: field.name, text: value }] : []))
  const together = board.can.bulk === 'together'
  // What is typed to be given is a label. What is removed is looked for in the tickets as it is.
  const meant = field.kind === 'choice' || (listed && how === 'remove') ? value.trim() : valueOf(field, value.trim())
  const wanted = picked ? bulkChanges(chosen, field, listed ? how : 'set', meant) : []
  const isUnclear = picked && listed && how === 'remove' && meantBy(chosen, field, value.trim()).length > 1
  const barred = new Set(chosen.filter((task) => isBarred(task, field.id, labelOf(field, value))).map((task) => task.key))
  const changes = wanted.filter((change) => !barred.has(change.key))
  const cannot = wanted.filter((change) => barred.has(change.key)).map((change) => change.key)
  // Without can_go only the source knows, and it is asked with the change.
  const mayRefuse = field.id === 'status' && chosen.some((task) => task.can_go === undefined)
  const tooMany = changes.length > MAX_CHANGES
  const same = chosen.length - wanted.length
  const pick = (next: string) => {
    clearError()
    setValue(next)
    setPicked(listed ? next.trim() !== '' : true)
  }

  if (told) {
    const { outcomes, cannot } = told
    const open = outcomes.filter((outcome) => !outcome.done)
    const count = { done: outcomes.length - open.length, unsure: open.filter((outcome) => outcome.unsure).length, skipped: cannot.length }
    const refused = open.length - count.unsure
    const rest = [
      count.unsure > 0 && `${count.unsure} may have changed`,
      refused > 0 && `${refused} ${refused === 1 ? 'was' : 'were'} not changed`,
      count.skipped > 0 && `${count.skipped} cannot go there`,
    ].filter(Boolean)
    return (
      <Dialog open onOpenChange={onOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{rest.length === 0 ? `${plural(count.done, 'ticket')} changed` : `${count.done} of ${plural(outcomes.length + cannot.length, 'ticket')} ${count.unsure > 0 ? 'confirmed changed' : 'changed'}`}</DialogTitle>
            <DialogDescription>{rest.length === 0 ? 'All of them have the new value.' : `${rest.join(', ')}. These are still selected:`}</DialogDescription>
          </DialogHeader>
          {rest.length > 0 && (
            <ul className="max-h-[50vh] space-y-2 overflow-y-auto text-sm">
              {[...open.map((outcome) => ({ key: outcome.key, why: outcomeText(outcome) })), ...cannot.map((key) => ({ key, why: `It cannot go to ${labelOf(field, value)}.` }))].map(({ key, why }) => (
                <li key={key} className="break-words">
                  <span className="font-mono text-xs">{key}</span> {why}
                </li>
              ))}
            </ul>
          )}
          <DialogFooter>
            <Button className="min-tap-44" onClick={onClose}>
              Close
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    )
  }
  const name = field.name.toLowerCase()
  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            Change {name} of {plural(chosen.length, 'ticket')}
          </DialogTitle>
          <DialogDescription>{together ? 'All of them are changed, or none.' : 'They are changed one after the other. One that fails does not stop the others.'}</DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(event) => {
            event.preventDefault()
            void run(async () => {
              const outcomes = await saveMany(changes, together)
              setTold({ outcomes, cannot })
              onDone([...cannot, ...outcomes.filter((outcome) => !outcome.done).map((outcome) => outcome.key)])
            })
          }}
        >
          {listed && <Segmented aria-label="What to do" options={[{ value: 'add', label: 'Add' }, { value: 'remove', label: 'Remove' }]} value={how} onChange={(next) => setHow(next === 'remove' ? 'remove' : 'add')} />}
          {field.kind === 'choice' ? (
            <select aria-label={field.name} className={fieldLook} value={picked ? value : '\u0000'} disabled={pending} onChange={(event) => pick(event.target.value)}>
              <option value={'\u0000'} disabled>
                Choose…
              </option>
              {choicesOf(field).map((one) => (
                <option key={one.value} value={one.value}>
                  {one.label || 'None'}
                </option>
              ))}
            </select>
          ) : (
            <>
              <input aria-label={field.name} list="bulk-values" className={fieldLook} value={value} readOnly={pending} onChange={(event) => pick(event.target.value)} />
              <Offers id="bulk-values" values={how === 'remove' ? offersOf(board, field.id, chosen, 'remove') : offersOf(board, field.id, all)} />
            </>
          )}
          {picked && (
            <p aria-live="polite" className="max-h-40 overflow-y-auto break-words text-sm text-muted-foreground">
              {isUnclear
                ? 'Different entries look like this, so it is not clear which one to remove. Remove it in each ticket.'
                : tooMany
                ? `That is ${changes.length} tickets. At most ${MAX_CHANGES} can be changed at once.`
                : `${plural(changes.length, 'ticket')} will ${mayRefuse ? 'be tried' : 'change'}.${same > 0 ? ` ${same} ${same === 1 ? 'is' : 'are'} that way already.` : ''}`}
              {cannot.length > 0 && ` ${plural(cannot.length, 'ticket')} cannot go there: ${cannot.join(', ')}.`}
              {mayRefuse && ' Those that cannot go there are named afterwards.'}
            </p>
          )}
          {error && (
            <p role="alert" className="break-words text-sm text-destructive-text">
              {error}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" className="min-tap-44" disabled={pending} onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" className="min-tap-44" disabled={pending || changes.length === 0 || tooMany}>
              {pending ? 'Changing…' : `Change ${changes.length || ''}`}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** So many fields have a button of their own. The others are behind "More". */
const BUTTONS = 3
/** What is changed most in many tickets comes first. */
const FIRST = ['status', 'priority', 'labels', 'people']
const placeOf = ({ id }: TaskField) => (FIRST.includes(id) ? FIRST.indexOf(id) : FIRST.length)

interface BarProps extends BulkProps {
  onAll: () => void
  onNone: () => void
  onPlan: (wish: PlanWish) => void
  /** Makes what will hold them. Not there where no such ticket can be made. */
  onGather?: () => void
}

/** What can be done with the selected tickets. */
export function BulkBar({ onAll, onNone, onPlan, onGather, ...props }: BarProps) {
  const { board, tasks, all } = props
  const fields = board.fields.filter((one) => one.bulk && isEdited(one)).sort((a, b) => placeOf(a) - placeOf(b))
  const holder = board.parent.toLowerCase()
  const more = [
    ...fields.slice(BUTTONS).map((one) => ({ name: `${one.name}…`, run: () => setField(one) })),
    ...(board.can.order ? [{ name: `Move to ${holder}…`, run: () => onPlan({ kind: 'move', tasks }) }] : []),
    ...(board.can.order && onGather ? [{ name: `New ${holder} of these…`, run: onGather }] : []),
  ]
  const [field, setField] = useState<TaskField | null>(null)
  return (
    <>
      {tasks.length > 0 && (
        <div
          role="toolbar"
          aria-label="Selected tickets"
          className="dock dock-floating fixed inset-x-3 bottom-[calc(var(--dock-space)+0.25rem)] z-30 mx-auto flex w-fit max-w-[calc(100vw-1.5rem)] flex-wrap items-center gap-1.5 rounded-[1.375rem] px-3 py-2"
        >
          <span aria-live="polite" className="px-1.5 text-sm font-medium tabular-nums">
            {tasks.length} selected
          </span>
          {fields.slice(0, BUTTONS).map((one) => (
            <Button key={one.id} size="sm" variant="secondary" className="min-tap-44" onClick={() => setField(one)}>
              {one.name}
            </Button>
          ))}
          {board.can.merge && tasks.length > 1 && (
            <Button size="sm" variant="secondary" className="min-tap-44" onClick={() => onPlan({ kind: 'merge', tasks })}>
              Merge
            </Button>
          )}
          {more.length > 0 && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="sm" variant="secondary" className="min-tap-44">
                  More…
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {more.map(({ name, run }) => (
                  <DropdownMenuItem key={name} className="min-tap-44" onSelect={run}>
                    {name}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          {tasks.length < all.length && (
            <Button size="sm" variant="ghost" className="min-tap-44" onClick={onAll}>
              All {all.length} shown
            </Button>
          )}
          <Button size="sm" variant="ghost" className="min-tap-44" onClick={onNone}>
            None
          </Button>
        </div>
      )}
      {field && <BulkDialog key={field.id} field={field} onClose={() => setField(null)} {...props} />}
    </>
  )
}
