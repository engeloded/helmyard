import { useState } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { TaskGroup } from '@/lib/tasks/groups'
import { cn } from '@/lib/utils'
import { TaskRow, type RowContext } from './TaskRow'

/** So many rows of a group are drawn at once. */
export const ROWS_DRAWN = 200

function Group({ group, folded, onFold, ...context }: { group: TaskGroup; folded: boolean; onFold: () => void } & RowContext) {
  const [drawn, setDrawn] = useState(ROWS_DRAWN)
  const rows = group.items.slice(0, drawn)
  const Chevron = folded ? ChevronRight : ChevronDown
  return (
    <section aria-label={group.title} className="min-w-0">
      <h2>
        <button
          type="button"
          aria-expanded={!folded}
          onClick={onFold}
          className="min-tap-44 flex w-full items-center gap-1.5 rounded-lg px-1.5 py-1 text-left text-sm font-medium text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Chevron aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 break-words">{group.title}</span>
          <span className="text-xs font-normal tabular-nums">{group.items.length}</span>
        </button>
      </h2>
      {!folded && (
        <div className="glass mt-1 overflow-hidden rounded-[1.375rem]">
          {group.epic && <TaskRow as="div" task={group.epic} {...context} />}
          {rows.length > 0 && (
            <ul className={cn('divide-y divide-border', group.epic && 'border-t border-border pl-4')}>
              {rows.map((task) => (
                <TaskRow key={task.key} task={task} {...context} />
              ))}
            </ul>
          )}
          {group.items.length > drawn && (
            <Button variant="ghost" className="min-tap-44 w-full rounded-none" onClick={() => setDrawn(drawn + ROWS_DRAWN)}>
              Show {Math.min(ROWS_DRAWN, group.items.length - drawn)} more of {group.items.length}
            </Button>
          )}
        </div>
      )}
    </section>
  )
}

/** The tickets in their groups, one below the other or side by side. */
export function TaskGroups({ groups, columns, ...context }: { groups: TaskGroup[]; columns: boolean } & RowContext) {
  const [folded, setFolded] = useState<ReadonlySet<string>>(new Set())
  const fold = (id: string) => setFolded(new Set(folded.has(id) ? [...folded].filter((other) => other !== id) : [...folded, id]))
  return (
    <div className={columns ? 'flex snap-x items-start gap-4 overflow-x-auto pb-3 [&>section]:w-[min(20rem,85vw)] [&>section]:shrink-0 [&>section]:snap-start' : 'space-y-5'}>
      {groups.map((group) => (
        <Group key={group.id} group={group} folded={folded.has(group.id)} onFold={() => fold(group.id)} {...context} />
      ))}
    </div>
  )
}
