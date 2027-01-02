import { useEffect, useState, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { applyTasks, lookTasks } from '@/api/tasks'
import type { BoardAt, TaskDetail, TaskRef } from '@/api/tasks'
import { useDialogAction } from '@/hooks/useDialogAction'
import { failureText, isRefusal } from '@/hooks/useTaskChanges'
import { orderPlan, shifted } from '@/lib/tasks/plans'
import { ReadAnew } from './ElsewhereNotes'

interface Props {
  board: BoardAt
  epic: TaskDetail
  draw: (ref: TaskRef) => ReactNode
  onReread: () => Promise<unknown>
  onAdd: () => void
  /** Whether there is an order that is not saved. */
  onUnsaved: (isUnsaved: boolean) => void
}

/** What an epic holds, with buttons for the order. It is saved once, when it is as wanted. */
export function EpicOrder({ board, epic, draw, onReread, onAdd, onUnsaved }: Props) {
  const before = epic.members.map(({ key }) => key)
  const [order, setOrder] = useState<{ from: string; keys: string[] } | null>(null)
  const { pending, error, clearError, run } = useDialogAction(() => {})
  // An order of other tickets than it holds now is out of date.
  const keys = order?.from === before.join() ? order.keys : before
  const plan = orderPlan(epic.key, before, keys)
  const isUnsaved = plan !== null
  useEffect(() => {
    onUnsaved(isUnsaved)
    return () => onUnsaved(false)
  }, [isUnsaved, onUnsaved])
  const members = new Map(epic.members.map((ref) => [ref.key, ref]))
  const shift = (at: number, step: -1 | 1) => {
    clearError()
    setOrder({ from: before.join(), keys: shifted(keys, at, step) })
  }
  const save = () =>
    run(async () => {
      const look = await lookTasks(board, plan!)
      if (look.problems.length > 0 || !look.code) throw new Error(look.problems.join(' ') || 'It cannot be ordered like this.')
      // Somebody can have changed the list since it was shown. Only the order on the screen is saved.
      const [holder, ...others] = look.holders
      if (others.length > 0 || holder?.key !== epic.key || holder.holds.join() !== keys.join()) {
        await onReread()
        throw new Error('What it holds has changed meanwhile. Nothing was done. Look at the order and save it again.')
      }
      let isDone: boolean
      try {
        isDone = (await applyTasks(board, plan!, look.code)).done
      } catch (failure) {
        if (!isRefusal(failure)) await onReread()
        throw new Error(failureText(failure), { cause: failure })
      }
      await onReread()
      if (!isDone) throw new Error('The board has changed meanwhile. Nothing was done. Look at the order and save it again.')
    })
  return (
    <div className="space-y-2">
      <ol className="space-y-0.5 text-sm">
        {keys.map((key, at) => (
          <li key={key} className="flex min-w-0 items-center gap-1">
            <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2">{draw(members.get(key)!)}</span>
            {([[-1, 'earlier', ArrowUp], [1, 'later', ArrowDown]] as const).map(([step, word, Icon]) => (
              <Tip key={word} label={step < 0 ? 'Earlier' : 'Later'}>
                <Button
                  variant="ghost"
                  size="sm"
                  className="min-tap-44 h-8 w-8 shrink-0 p-0 aria-disabled:opacity-40"
                  aria-label={`${key} ${word}`}
                  // Disabled it would lose the focus on the way to the end.
                  aria-disabled={pending || at + step < 0 || at + step >= keys.length}
                  onClick={() => !pending && shift(at, step)}
                >
                  <Icon aria-hidden="true" className="h-4 w-4" />
                </Button>
              </Tip>
            ))}
          </li>
        ))}
      </ol>
      {error && (
        <p role="alert" className="break-words text-sm text-destructive-text">
          {error}
        </p>
      )}
      {error && <ReadAnew />}
      <div className="flex flex-wrap items-center gap-2">
        {plan ? (
          <>
            <Button size="sm" className="min-tap-44" disabled={pending} onClick={() => void save()}>
              {pending ? 'Saving…' : 'Save the order'}
            </Button>
            <Button size="sm" variant="outline" className="min-tap-44" disabled={pending} onClick={() => { clearError(); setOrder(null) }}>
              Undo
            </Button>
          </>
        ) : (
          <Button size="sm" variant="outline" className="min-tap-44" onClick={onAdd}>
            <Plus aria-hidden="true" className="mr-1 h-4 w-4" />
            Add a ticket…
          </Button>
        )}
      </div>
    </div>
  )
}
