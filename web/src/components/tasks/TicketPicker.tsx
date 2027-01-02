import { useMemo, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import type { Task } from '@/api/tasks'
import { fitting } from '@/lib/tasks/groups'
import { StateMark } from './TaskRow'

const SHOWN = 20

/** Tickets to tick, with a field that finds them. */
export function TicketPicker({ tasks, picked, onPicked }: { tasks: Task[]; picked: string[]; onPicked: (keys: string[]) => void }) {
  const [words, setWords] = useState('')
  const [count, setCount] = useState(SHOWN)
  const found = useMemo(() => (words.trim() ? fitting(tasks, words.trim()) : tasks), [tasks, words])
  return (
    <div className="min-w-0 space-y-2">
      <Input
        type="search"
        aria-label="Find a ticket"
        placeholder="Find a ticket"
        className="min-tap-44 text-base md:text-sm"
        value={words}
        onChange={(event) => {
          setWords(event.target.value)
          setCount(SHOWN)
        }}
        // Enter in the search is not yet a yes to the plan.
        onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()}
      />
      <ul aria-label="Tickets" className="max-h-56 overflow-y-auto">
        {found.slice(0, count).map((task) => (
          <li key={task.key}>
            <label className="min-tap-44 flex min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-sm hover:bg-accent/60">
              <Checkbox
                checked={picked.includes(task.key)}
                aria-label={`${task.key} ${task.title}`}
                onCheckedChange={(next) => onPicked(next === true ? [...picked, task.key] : picked.filter((key) => key !== task.key))}
              />
              <StateMark state={task.state} status={task.status} />
              <span className="min-w-0 flex-1 break-words">{task.title || task.key}</span>
              <span className="shrink-0 font-mono text-xs text-muted-foreground">{task.key}</span>
            </label>
          </li>
        ))}
      </ul>
      {found.length === 0 && <p className="text-sm text-muted-foreground">No ticket in the list has that.</p>}
      {found.length > count && (
        <Button type="button" variant="ghost" size="sm" className="min-tap-44" onClick={() => setCount(count + SHOWN)}>
          Show more of {found.length}
        </Button>
      )}
    </div>
  )
}
