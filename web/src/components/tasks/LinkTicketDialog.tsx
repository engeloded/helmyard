import { useEffect, useMemo, useState } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { Task, TaskBoard, TaskMade, TicketAt } from '@/api/tasks'
import { useDialogAction } from '@/hooks/useDialogAction'
import { useTaskList } from '@/hooks/useTasks'
import { labelOf, NOT_HERE, typedIn } from '@/lib/tasks/fields'
import { fitting } from '@/lib/tasks/groups'
import { fieldLook, labelLook } from '@/lib/tasks/look'
import { useTyped } from '@/lib/tasks/origins'
import { useUnsaved, withinOf } from '@/lib/workspace/edits'
import { NewTaskDialog, type NewTask } from './NewTaskDialog'
import { TaskNotes } from './TaskNotes'
import { LoseTextDialog } from './TaskQuestions'
import { StateMark } from './TaskRow'

/** So many tickets stand there at first, and so many more each time that somebody asks. */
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
  /** The one that is chosen. */
  id: string
  onBoard: (id: string) => void
  /** What the session is called. */
  name: string
  /** The ticket that it has by now. */
  linked?: string
  /** The name of the source of these boards. */
  source?: string
  onLink: (ticket: TicketAt) => Promise<void>
  onClose: () => void
}

/** Whether something was written for a new ticket. The title that it began with is not. */
const isWritten = (draft: NewTask, name: string) =>
  Object.entries(draft).some(([id, values]) => values.some((value) => value.trim() !== '' && !(id === 'title' && value === name)))

/** Links a session to a ticket that is there, or to a new one. */
export function LinkTicketDialog({ boards, id, onBoard, name, linked, source, onLink, onClose }: Props) {
  const [words, setWords] = useState('')
  const [count, setCount] = useState(SHOWN)
  const [isNew, setNew] = useState(false)
  /** By board: each has fields and choices of its own. */
  const [drafts, setDrafts] = useState<Record<string, NewTask>>({})
  const [made, setMade] = useState<TaskMade | null>(null)
  const [isLinked, setLinked] = useState(false)
  const [isLeaving, setLeaving] = useState(false)
  /** The ticket that was chosen while something is written for a new one. */
  const [instead, setInstead] = useState<string | null>(null)
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)
  const board = boards.find((one) => one.id === id)
  const { list, error: listError, refresh, asking } = useTaskList(board && { board }, '')
  const found = useMemo(() => {
    const tasks = list?.items ?? []
    return words.trim() ? fitting(tasks, words.trim()) : likely(tasks, name)
  }, [list, words, name])
  const link = (key: string, isWhole = true) =>
    run(async () => {
      await onLink({ project: board!.project, board: board!.id, origin: board!.origin, key })
      setLinked(true)
      if (isWhole) onClose()
    })
  const draft = drafts[id] ?? {}
  const setDraft = (next: NewTask) => setDrafts((last) => ({ ...last, [id]: next }))
  const isWhole = ({ lost, unread }: TaskMade) => lost.length === 0 && !unread
  // What the source dropped or may have dropped is nowhere else.
  const kept = made && board ? board.fields.filter(({ id, name: called }) => (made.unread || made.lost.includes(called)) && draft[id]?.length) : []
  /** What was chosen or typed, as the user read it. */
  const wordsIn = (id: string) => draft[id].map((value) => labelOf(board?.fields.find((field) => field.id === id), value)).join(', ')
  /** There is text that would be lost with the dialog. Once a ticket is made, only what it did not take. */
  const isUnsaved = made ? kept.length > 0 : Object.values(drafts).some((one) => isWritten(one, name))
  useUnsaved(isUnsaved, useRouterState({ select: (s) => withinOf(s.location.href, []) }))
  useEffect(() => {
    if (!isUnsaved) return
    const hold = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', hold)
    return () => window.removeEventListener('beforeunload', hold)
  }, [isUnsaved])
  /** Another board of this project can be a new one now, with this one still open. */
  const dropDraft = (project: string, ended?: string) => {
    if (project === boards[0]?.project) setDrafts((last) => Object.fromEntries(Object.entries(last).filter(([at]) => at !== (ended ?? at))))
  }
  useTyped(() => {
    if (made) return kept.map(({ id, name: called }) => ({ label: `${made.ticket.key || 'New ticket'}, ${called}`, text: wordsIn(id) }))
    return isUnsaved ? Object.entries(drafts).flatMap(([at, one]) => typedIn(one).map((text) => ({ ...text, board: at }))) : []
  }, dropDraft)
  // A slip beside the dialog, or Escape, would lose the only copy of a text.
  const close = (open: boolean) => (!open && !pending && isUnsaved ? setLeaving(true) : onOpenChange(open))
  const leaving = isLeaving && <LoseTextDialog onLeave={onClose} onStay={() => setLeaving(false)} />
  if (board && made) {
    const { ticket, lost, unread } = made
    // One that is not on this board has no key, and no session is linked to nothing.
    const isAway = !ticket.key
    const isThere = !isAway && (isLinked || linked === ticket.key)
    return (
      <Dialog open onOpenChange={close}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{isAway ? NOT_HERE : `${ticket.key} is created`}</DialogTitle>
            <DialogDescription>{isAway ? 'The session is not linked to it.' : isThere ? 'The session is linked to it.' : pending ? 'Linking the session…' : 'It could not be confirmed that the session is linked to it.'}</DialogDescription>
          </DialogHeader>
          <div className="min-w-0 space-y-3 text-sm">
            {error && !isThere && (
              <p role="alert" className="break-words text-destructive-text">
                {error}
              </p>
            )}
            {unread && !isAway && <p>It could not be read back, so look whether all is there.</p>}
            {!unread && lost.length > 0 && <p>Not taken over: {lost.join(', ')}.</p>}
            {kept.length > 0 && (
              <dl className="max-h-72 space-y-2 overflow-y-auto">
                {kept.map(({ id, name: called }) => (
                  <div key={id}>
                    <dt className={labelLook}>{called}, as you wrote it</dt>
                    <dd className="whitespace-pre-wrap break-words">{wordsIn(id)}</dd>
                  </div>
                ))}
              </dl>
            )}
          </div>
          <DialogFooter>
            <Button variant={isThere ? 'default' : 'outline'} className="min-tap-44" disabled={pending} onClick={onClose}>
              Close
            </Button>
            {!isThere && !isAway && (
              <Button className="min-tap-44" disabled={pending} onClick={() => void link(ticket.key, isWhole(made))}>
                {pending ? 'Linking…' : 'Link again'}
              </Button>
            )}
          </DialogFooter>
          {leaving}
        </DialogContent>
      </Dialog>
    )
  }
  if (board && isNew) {
    return (
      <NewTaskDialog
        board={board}
        source={source}
        tasks={list?.items ?? []}
        draft={draft}
        onDraft={setDraft}
        onMade={(next) => {
          setMade(next)
          if (next.ticket.key) void link(next.ticket.key, isWhole(next))
        }}
        onClose={() => setNew(false)}
      />
    )
  }
  const problem = error ?? listError
  return (
    <Dialog open onOpenChange={close}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Link a ticket</DialogTitle>
          <DialogDescription>To the session {name}.</DialogDescription>
        </DialogHeader>
        <div className="min-w-0 space-y-3">
          {boards.length > 1 && (
            <select aria-label="Board" className={fieldLook} value={id} disabled={pending} onChange={(event) => onBoard(event.target.value)}>
              {boards.map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name}
                </option>
              ))}
            </select>
          )}
          <Input type="search" aria-label="Find a ticket" placeholder="Find a ticket" className="min-tap-44 text-base md:text-sm" value={words} onChange={(event) => {
            setWords(event.target.value)
            setCount(SHOWN)
          }} />
          {problem && (
            <p role="alert" className="break-words text-sm text-destructive-text">
              {problem}
            </p>
          )}
          {list && <TaskNotes list={list} asking={asking} onTryAgain={() => void refresh()} />}
          <ul aria-label="Tickets" className="max-h-72 overflow-y-auto">
            {found.slice(0, count).map((task) => (
              <li key={task.key}>
                <button
                  type="button"
                  disabled={pending}
                  className="min-tap-44 flex w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-left text-sm hover:bg-accent/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring disabled:opacity-50"
                  onClick={() => (isUnsaved ? setInstead(task.key) : void link(task.key))}
                >
                  <StateMark state={task.state} status={task.status} />
                  <span className="min-w-0 flex-1 break-words">{task.title || task.key}</span>
                  <span className="shrink-0 font-mono text-xs text-muted-foreground">{task.key}</span>
                </button>
              </li>
            ))}
          </ul>
          {list && found.length === 0 && !list.loading && !list.problem && !list.truncated && <p className="text-sm text-muted-foreground">No open ticket has that.</p>}
          {(!list || (list.loading && found.length === 0)) && !problem && <p className="text-sm text-muted-foreground">Loading tickets…</p>}
          {found.length > count && (
            <Button variant="ghost" size="sm" className="min-tap-44" onClick={() => setCount(count + SHOWN)}>
              Show more of {found.length}
            </Button>
          )}
          {board?.can.create && (
            <Button variant="outline" size="sm" className="min-tap-44" disabled={pending} onClick={() => {
              if (Object.keys(draft).length === 0) setDraft({ title: [name] })
              setNew(true)
            }}>
              <Plus aria-hidden="true" className="mr-1 h-4 w-4" />
              New ticket from this session
            </Button>
          )}
        </div>
        {leaving}
        {instead !== null && (
          <LoseTextDialog
            what="What you wrote for a new ticket"
            onStay={() => setInstead(null)}
            onLeave={() => {
              setDrafts({})
              setInstead(null)
              void link(instead)
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
