import { useMemo, useState } from 'react'
import { Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { Task, TaskBoard } from '@/api/tasks'
import { useDialogAction } from '@/hooks/useDialogAction'
import { useTaskList } from '@/hooks/useTasks'
import { matches } from '@/lib/tasks/groups'
import { fieldLook } from '@/lib/tasks/look'
import { NewTaskDialog, type NewTask } from './NewTaskDialog'
import { StateMark } from './TaskRow'

/** So many tickets stand there to choose from. Words find the others. */
const SHOWN = 20
/** Shorter words say little about what a session does. */
const SHORTEST = 4

const wordsOf = (text: string) => new Set(text.toLowerCase().split(/[^\p{L}\p{N}]+/u).filter((word) => word.length >= SHORTEST))

/** The tickets that share the most words with the name of the session come first. */
function likely(tasks: Task[], name: string): Task[] {
  const wanted = wordsOf(name)
  const shared = new Map(tasks.map((task) => [task.key, [...wordsOf(task.title)].filter((word) => wanted.has(word)).length]))
  return [...tasks].sort((a, b) => shared.get(b.key)! - shared.get(a.key)!)
}

interface Props {
  boards: TaskBoard[]
  /** What the session is called. */
  name: string
  onLink: (ticket: { board: string; key: string }) => Promise<void>
  onClose: () => void
}

/** Links a session to a ticket that is there, or to a new one. */
export function LinkTicketDialog({ boards, name, onLink, onClose }: Props) {
  const [id, setId] = useState(boards[0]?.id)
  const [words, setWords] = useState('')
  const [draft, setDraft] = useState<NewTask | null>(null)
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)
  const board = boards.find((one) => one.id === id)
  const { list, error: listError } = useTaskList(board && { board: board.id }, '')
  const found = useMemo(() => {
    const tasks = list?.items ?? []
    return words.trim() ? tasks.filter((task) => matches(task, words.trim())) : likely(tasks, name)
  }, [list, words, name])
  const link = (key: string) => run(() => onLink({ board: board!.id, key }))
  if (board && draft) {
    return (
      <NewTaskDialog
        board={board}
        tasks={list?.items ?? []}
        draft={draft}
        onDraft={setDraft}
        onMade={({ ticket }) => {
          setDraft(null)
          void link(ticket.key)
        }}
        onClose={() => setDraft(null)}
      />
    )
  }
  const problem = error ?? listError
  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Link a ticket</DialogTitle>
          <DialogDescription>To the session {name}.</DialogDescription>
        </DialogHeader>
        <div className="min-w-0 space-y-3">
          {boards.length > 1 && (
            <select aria-label="Board" className={fieldLook} value={id} disabled={pending} onChange={(event) => setId(event.target.value)}>
              {boards.map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name}
                </option>
              ))}
            </select>
          )}
          <Input type="search" aria-label="Find a ticket" placeholder="Find a ticket" value={words} onChange={(event) => setWords(event.target.value)} />
          {problem && (
            <p role="alert" className="break-words text-sm text-destructive-text">
              {problem}
            </p>
          )}
          <ul aria-label="Tickets" className="max-h-72 overflow-y-auto">
            {found.slice(0, SHOWN).map((task) => (
              <li key={task.key}>
                <button
                  type="button"
                  disabled={pending}
                  className="min-tap-44 flex w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-left text-sm hover:bg-accent/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring disabled:opacity-50"
                  onClick={() => void link(task.key)}
                >
                  <StateMark state={task.state} status={task.status} />
                  <span className="min-w-0 flex-1 break-words">{task.title || task.key}</span>
                  <span className="shrink-0 font-mono text-xs text-muted-foreground">{task.key}</span>
                </button>
              </li>
            ))}
          </ul>
          {list && found.length === 0 && !list.loading && <p className="text-sm text-muted-foreground">No open ticket has that.</p>}
          {(!list || (list.loading && found.length === 0)) && !problem && <p className="animate-pulse text-sm text-muted-foreground">Loading tickets…</p>}
          {found.length > SHOWN && <p className="text-xs text-muted-foreground">And {found.length - SHOWN} more. Type a word to find one.</p>}
          {board?.can.create && (
            <Button variant="outline" size="sm" className="min-tap-44" disabled={pending} onClick={() => setDraft({ title: [name] })}>
              <Plus aria-hidden="true" className="mr-1 h-4 w-4" />
              New ticket from this session
            </Button>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
