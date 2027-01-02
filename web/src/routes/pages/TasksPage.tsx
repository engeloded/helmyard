import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { useNavigate, useRouter, useRouterState, useSearch } from '@tanstack/react-router'
import { LaunchDialog } from '@/components/LaunchDialog'
import { BulkBar } from '@/components/tasks/BulkBar'
import { KeysDialog } from '@/components/tasks/KeysDialog'
import { NewTaskDialog, type NewTask } from '@/components/tasks/NewTaskDialog'
import { PlanDialogs, type PlanWish } from '@/components/tasks/PlanDialogs'
import { TaskGroups } from '@/components/tasks/TaskGroups'
import { TaskHead } from '@/components/tasks/TaskHead'
import { TaskNotes } from '@/components/tasks/TaskNotes'
import { TaskPanel, type PanelWish } from '@/components/tasks/TaskPanel'
import { LoseTextDialog, TaskQuestions } from '@/components/tasks/TaskQuestions'
import { UnsavedTasks } from '@/components/tasks/UnsavedTasks'
import type { Task, TaskMade } from '@/api/tasks'
import type { TicketStart } from '@/hooks/useActionPrompt'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useTask, useTaskBoards, useTaskList, useTaskProjects } from '@/hooks/useTasks'
import { useTaskChanges } from '@/hooks/useTaskChanges'
import { useTaskKeys } from '@/hooks/useTaskKeys'
import { plural } from '@/lib/plural'
import { MAX_CHANGES } from '@/lib/tasks/fields'
import { formatRelative } from '@/lib/relativeTime'
import { arrange, foldOf, isOrderPartial } from '@/lib/tasks/arrange'
import { asksForClosed, facetsOf } from '@/lib/tasks/facets'
import { relate } from '@/lib/tasks/relations'
import { keepProject, lastProject } from '@/lib/tasks/lastProject'
import { LineStore } from '@/lib/tasks/lines'
import { parseTasksSearch, type TasksSearch } from '@/lib/tasks/search'
import { useMediaQuery } from '@/lib/useMediaQuery'
import { errorMessage } from '@/lib/errorMessage'
import { cn } from '@/lib/utils'
import { useShell } from '../shellContext'
import { Alert } from '@/components/ui/alert'

const note = 'py-10 text-center text-sm text-muted-foreground'
const NONE: ReadonlySet<string> = new Set()
/** How long after the last key the filter goes into the address. */
const FILTER_MS = 300
/** Where the draft of an epic for selected tickets is among those of the boards, which all have a name. */
const GATHERED = ''

/** The rows as they are drawn, without those of a closed group. */
const rowsIn = (list: HTMLElement | null) => [...(list?.querySelectorAll<HTMLElement>('[data-row]') ?? [])]

/** What stands between backticks is a command. */
const withCommands = (text = '') => text.split('`').map((part, i) => (i % 2 ? <code key={i} className="break-words font-mono">{part}</code> : part))

/** The tickets of a board, and the one that is open. The address has both. */
export function TasksPage() {
  const { snapshot, toast } = useShell()
  const navigate = useNavigate()
  const router = useRouter()
  const address = useSearch({ strict: false }) as Record<string, unknown>
  const search = useMemo(() => parseTasksSearch(address), [address])
  const isWide = useMediaQuery('(min-width: 1024px)')

  // The daemon announces new tickets; the sessions of a ticket change with the live ones.
  const stamp = `${snapshot?.tickets_updated_at} ${snapshot?.sessions.map((s) => `${s.id} ${s.ticket_key ?? ''}`).join()}`
  const { projects, error: projectsError, again: againProjects } = useTaskProjects()
  const [last] = useState(lastProject)
  // Two projects can have a board or a ticket of that name, and the last project would be a guess.
  const isVague = !search.project && Boolean(search.board || search.ticket) && (projects?.length ?? 0) > 1
  const project = search.project ? projects?.find(({ name }) => name === search.project) : isVague ? undefined : (projects?.find(({ name }) => name === last) ?? projects?.[0])
  const { told, error: boardsError, again } = useTaskBoards(project?.name, String(snapshot?.tickets_updated_at))
  const boards = told?.boards ?? []
  const board = search.board ? boards.find((one) => one.id === search.board) : boards[0]
  const { list, error, refresh, asking, reread } = useTaskList(board && !board.problem ? { board, closed: asksForClosed(board, search) || undefined, q: board.can.search ? search.q : undefined } : undefined, stamp)
  const open = search.ticket
  const { task, error: taskError, reread: rereadTask } = useTask(board, open, stamp)
  const { asking: question, save, saveMany } = useTaskChanges(board, () => Promise.all([reread(), rereadTask()]))
  const ticketAt = (key?: string) => JSON.stringify([board?.project, board?.id, key])
  const openNow = useRef('')
  openNow.current = ticketAt(open)
  const isGone = useRef(false)
  useEffect(() => {
    isGone.current = false
    return () => void (isGone.current = true)
  }, [])
  /** The lines that are being written or were not saved. They outlive the panel. */
  const [typed] = useState(() => new LineStore())
  const isLeaving = useSyncExternalStore(typed.subscribe, typed.isLeaving)
  /** Leaving a field saves it, so its ticket can be closed by the time that it fails. */
  const saveOne: typeof save = async (change) => {
    const saved = await save(change)
    if (!saved.done && !saved.kept && (isGone.current || openNow.current !== ticketAt(change.key))) {
      const isKept = !isGone.current && board?.fields.some((field) => field.id === change.field && field.kind === 'line')
      toast({ title: `${change.key} was not changed`, description: `${saved.error}${isKept ? ' What you typed is still there when you open it.' : ''}`, variant: 'destructive' })
    }
    return saved
  }
  /** The dialog that shows what became of each can be gone with the page by then. */
  const saveAll: typeof saveMany = async (changes, together) => {
    const outcomes = await saveMany(changes, together).catch((failure: unknown) => {
      if (isGone.current) toast({ title: `${changes.length} tickets were not changed`, description: errorMessage(failure), variant: 'destructive' })
      throw failure
    })
    const failed = outcomes.filter((outcome) => !outcome.done)
    if (isGone.current && failed.length > 0) {
      toast({ title: `${failed.length} of ${outcomes.length} tickets were not changed`, description: failed.map(({ key }) => key).join(', '), variant: 'destructive' })
    }
    return outcomes
  }
  usePageTitle(open ? `${open} · Tasks` : 'Tasks')

  const [words, setWords] = useState(search.filter ?? '')
  const [folded, setFolded] = useState<ReadonlySet<string>>(NONE)
  const [selected, setSelected] = useState<ReadonlySet<string>>(NONE)
  const [current, setCurrent] = useState<string>()
  const [wish, setWish] = useState<(PanelWish & { key: string }) | null>(null)
  const [start, setStart] = useState<TicketStart | null>(null)
  const [choosing, setChoosing] = useState(false)
  const [dialog, setDialog] = useState<'new' | 'keys' | null>(null)
  // By project and board, as each board has fields of its own and two projects can have one of that name.
  const [drafts, setDrafts] = useState<Record<string, NewTask>>({})
  const draftAt = board ? JSON.stringify([board.project, board.id]) : ''
  const setDraft = (draft: NewTask) => board && setDrafts((last) => ({ ...last, [draftAt]: draft }))
  const [plan, setPlan] = useState<PlanWish | null>(null)
  /** What a new epic is made for, and what is filled in for it. */
  const [gather, setGather] = useState<{ tasks: Task[]; draft: NewTask; isLeaving?: boolean } | null>(null)
  useEffect(() => {
    if (project) keepProject(project.name)
  }, [project])
  useEffect(() => {
    setSelected(NONE)
    setCurrent(undefined)
    setFolded(NONE)
    setPlan(null)
    setGather(null)
  }, [board?.project, board?.id])

  const items = useMemo(() => list?.items ?? [], [list])
  const relations = useMemo(() => relate(items), [items])
  const facets = useMemo(() => (board ? facetsOf(board, items, relations) : []), [board, items, relations])
  const sections = useMemo(() => (board ? arrange({ board, tasks: items, relations, facets, search, words, folded }) : []), [board, items, relations, facets, search, words, folded])
  // What is folded away is not shown, so neither a key nor a change of many reaches it.
  const lines = useMemo(() => sections.filter((section) => !folded.has(section.id)).flatMap((section) => section.lines), [sections, folded])
  const shown = useMemo(() => lines.filter((line) => !line.isPassed).map((line) => line.task), [lines])
  const fold = (id: string) => setFolded((last) => new Set(last.has(id) ? [...last].filter((one) => one !== id) : [...last, id]))
  const chosen = shown.filter((one) => selected.has(one.key))
  const canSelect = Boolean(board?.can.bulk) && Boolean(board?.fields.some((field) => field.bulk))

  const go = (next: TasksSearch, replace = true) => void navigate({ to: '/tasks', search: parseTasksSearch({ ...next }), replace })
  // The list makes room only for a ticket that can be shown: else nothing would lead back.
  const alone = Boolean(open) && !isWide && Boolean(board) && !board?.problem

  // The address follows the filter once the typing stops, and the filter follows Back.
  const filtered = useRef(search.filter ?? '')
  useEffect(() => {
    const next = words.trim()
    if (next === filtered.current) return
    const timer = setTimeout(() => {
      filtered.current = next
      // From the address of that moment: a ticket can have been opened meanwhile.
      void navigate({ to: '/tasks', search: (last: object) => parseTasksSearch({ ...last, filter: next }), replace: true })
    }, FILTER_MS)
    return () => clearTimeout(timer)
  }, [words, navigate])
  useEffect(() => {
    if ((search.filter ?? '') === filtered.current) return
    filtered.current = search.filter ?? ''
    setWords(search.filter ?? '')
  }, [search.filter])

  /** Puts a filter that is still being typed into the address of the list, before a ticket is opened from it. */
  const keepFilter = () => {
    const next = words.trim()
    if (next === filtered.current) return
    filtered.current = next
    // The place stays the same, so nothing has to be asked, and it happens at once.
    void navigate({ to: '/tasks', search: (last: object) => parseTasksSearch({ ...last, filter: next }), replace: true, ignoreBlocker: true })
    // Else the browser makes one step of this and the ticket that opens next, and Back has no filter.
    router.history.flush()
  }

  // Where there is no room for both, "Tickets" goes back to the list's own entry of the history, over
  // all tickets that were opened from it. Any other step would have Back show one of them again.
  const index = useRouterState({ select: (s) => s.location.state.__TSR_index })
  // Of the same state as the index: `search` follows a moment later.
  const isList = useRouterState({ select: (s) => !parseTasksSearch({ ...s.location.search }).ticket })
  const listAt = useRef<number>(undefined)
  useEffect(() => {
    if (isList) listAt.current = index
    // From before the list, a new step replaces it.
    else if (listAt.current !== undefined && index <= listAt.current) listAt.current = undefined
  }, [isList, index])

  const place = useRef<HTMLDivElement>(null)
  const left = useRef(0)
  const wasOpen = useRef(open)
  useEffect(() => {
    if (wasOpen.current === open) return
    const main = document.getElementById('main-content')
    if (main && !isWide) main.scrollTop = open ? 0 : left.current
    if (!open) rowsIn(place.current).find((row) => row.dataset.row === wasOpen.current)?.focus({ preventScroll: true })
    wasOpen.current = open
    // A wish is for the ticket that it was made for, and only once.
    setWish((last) => (last?.key === open ? last : null))
  }, [open, isWide])
  const close = () => {
    if (!open) return
    const back = (listAt.current ?? Infinity) - router.history.location.state.__TSR_index
    if (!isWide && back < 0) router.history.go(back)
    else go({ ...search, ticket: undefined })
  }

  const rows = () => rowsIn(place.current)
  const inTab = current && lines.some(({ task }) => task.key === current) ? current : lines[0]?.task.key
  const openTicket = (key: string | undefined) => {
    if (!key) return
    keepFilter()
    go({ ...search, filter: words, project: project?.name, board: board?.id, ticket: key }, Boolean(open) && isWide)
  }

  const anchor = useRef<string>(undefined)
  const select = (key: string, range: boolean) => {
    // What the tree shows only for what is below it cannot be selected.
    const able = new Set(shown.map((one) => one.key))
    if (!able.has(key)) return
    const keys = rows().map((row) => row.dataset.row!)
    const [from, to] = [keys.indexOf(anchor.current ?? key), keys.indexOf(key)]
    anchor.current = key
    setSelected((last) => {
      if (range && from >= 0 && to >= 0) return new Set([...last, ...keys.slice(Math.min(from, to), Math.max(from, to) + 1).filter((one) => able.has(one))])
      return new Set(last.has(key) ? [...last].filter((one) => one !== key) : [...last, key])
    })
  }

  const wishFor = (what: PanelWish['what']) => {
    // In the list it is the row with the focus, also beside another open ticket.
    const row = alone ? undefined : document.activeElement?.closest<HTMLElement>('[data-ticket]')?.dataset.ticket
    const key = row ?? open ?? inTab
    if (!key) return
    setWish((last) => ({ what, key, n: (last?.n ?? 0) + 1 }))
    if (open !== key) openTicket(key)
  }
  const filter = useRef<HTMLInputElement>(null)
  useTaskKeys({
    move: (step) => {
      if (alone) return
      const all = rows()
      const at = all.findIndex((row) => row.dataset.row === current)
      const next = all[at < 0 ? 0 : Math.min(all.length - 1, Math.max(0, at + step))]
      next?.focus()
      next?.scrollIntoView?.({ block: 'nearest' })
    },
    select: () => canSelect && !alone && inTab && select(inTab, false),
    open: () => openTicket(inTab),
    back: () => (open ? close() : setSelected(NONE)),
    filter: () => filter.current?.focus(),
    choose: () => !alone && setChoosing(true),
    fold: (isFolded) => {
      const line = lines.find(({ task }) => task.key === current)
      if (line?.hasParts && folded.has(foldOf(line.task.key)) !== isFolded) fold(foldOf(line.task.key))
    },
    create: () => board?.can.create && setDialog('new'),
    status: () => wishFor('status'),
    edit: () => wishFor('edit'),
    help: () => setDialog('keys'),
  }, isLeaving)

  const made = ({ ticket, lost, unread }: TaskMade) => {
    setDialog(null)
    // What the source dropped or may have dropped is not thrown away here too.
    const isKept = unread || board?.fields.some((field) => (field.kind === 'text' || field.kind === 'line') && lost.includes(field.name))
    if (!isKept) setDraft({})
    const kept = isKept ? ' What you wrote is still in the form for a new ticket.' : ''
    if (unread) toast({ title: `${ticket.key} is created`, description: `It could not be read back, so look whether all is there.${kept}`, variant: 'warning', sticky: true })
    else toast(lost.length > 0 ? { title: `${ticket.key} is created`, description: `Not taken over: ${lost.join(', ')}.${kept}`, variant: 'warning', sticky: true } : { title: `${ticket.key} is created` })
    void reread()
    openTicket(ticket.key)
  }

  const rereadAll = () => Promise.all([reread(), rereadTask()])
  const canGather = Boolean(board?.can.create) && board?.fields.some((field) => field.id === 'type' && field.new && field.values.includes(board.parent))
  const gatherThem = () => {
    if (chosen.length > MAX_CHANGES) toast({ title: `At most ${MAX_CHANGES} tickets can be moved at once`, variant: 'warning' })
    else setGather({ tasks: chosen, draft: { type: [board!.parent] } })
  }
  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(window.location.href)
      toast({ title: 'The link is copied' })
    } catch {
      toast({ title: 'The link could not be copied', description: 'Copy it from the address bar.', variant: 'destructive' })
    }
  }

  const context = {
    sessions: new Map(snapshot?.sessions.map((s) => [s.id, s])),
    snapshot,
    onStart: (ticket: TicketStart['ticket'], action: TicketStart['action']) => board && setStart({ board, ticket, action }),
  }
  const isFirstLoad = list ? list.loading && !list.fetched_at && !list.problem && items.length === 0 : !error
  return (
    // What is written while the page waits to be left would be lost. The questions are outside of it.
    <div className="space-y-5" inert={isLeaving}>
      <div hidden={alone} className="space-y-5">
        <TaskHead
          projects={projects ?? []}
          project={project}
          boards={boards}
          board={board}
          search={search}
          onSearch={(next) => go(next)}
          words={words}
          onWords={setWords}
          filter={filter}
          facets={facets}
          choosing={choosing}
          onChoosing={setChoosing}
          read={list?.fetched_at && `Read ${formatRelative(list.fetched_at)}`}
          busy={asking || (Boolean(list?.loading) && !error)}
          onRefresh={() => void (board && !board.problem ? refresh() : again())}
          onNew={() => setDialog('new')}
          onKeys={() => setDialog('keys')}
        />
        {boardsError && (
          <Alert>
            The boards could not be read: {boardsError}{' '}
            <button type="button" className="min-tap-44 underline underline-offset-2" onClick={() => void again()}>
              Try again
            </button>
          </Alert>
        )}
        {projectsError && (
          <Alert>
            The projects could not be read: {projectsError}{' '}
            <button type="button" className="min-tap-44 underline underline-offset-2" onClick={() => void againProjects()}>
              Try again
            </button>
          </Alert>
        )}
        {projects && isVague && (
          <p className={note}>
            This link does not say which project it is for.{' '}
            {projects.map(({ name }) => (
              <button key={name} type="button" className="min-tap-44 mx-1 underline underline-offset-2" onClick={() => go({ ...search, project: name })}>
                Open it in {name}
              </button>
            ))}
          </p>
        )}
        {projects && !project && !isVague && (
          <p className={note}>
            {projects.length === 0 ? 'No project has tickets.' : 'There is no project of that name with tickets.'}{' '}
            {projects.length > 0 && (
              <button type="button" className="min-tap-44 underline underline-offset-2" onClick={() => go({ project: projects[0].name })}>
                Go to {projects[0].name}
              </button>
            )}
          </p>
        )}
        {(project ? !told && !boardsError : !projects && !projectsError) && <p className={note}>Loading…</p>}
        {told && boards.length === 0 && <p className={note}>There is no board yet. {withCommands(told.source.none)}</p>}
        {told && boards.length > 0 && !board && (
          <p className={note}>
            There is no board of that name.{' '}
            <button type="button" className="min-tap-44 underline underline-offset-2" onClick={() => go({ project: project?.name, board: boards[0].id })}>
              Go to {boards[0].name}
            </button>
          </p>
        )}
        {board?.problem && (
          <Alert>
            {board.problem}{' '}
            <button type="button" className="min-tap-44 underline underline-offset-2" onClick={() => void again()}>
              Try again
            </button>
          </Alert>
        )}
        {board && !board.problem && board.why_not && <p className="text-sm text-muted-foreground">{board.why_not}</p>}
      </div>
      {board && !board.problem && (
        <div className={cn(open && isWide && 'grid grid-cols-[minmax(0,1fr)_minmax(22rem,30rem)] items-start gap-5')}>
          <div ref={place} hidden={alone} className={cn('min-w-0 space-y-4', chosen.length > 0 && 'pb-20')} onClickCapture={() => {
              left.current = document.getElementById('main-content')?.scrollTop ?? 0
              keepFilter()
            }}>
            {error && (
              <Alert>
                The tickets could not be read: {error}{' '}
                <button type="button" className="min-tap-44 underline underline-offset-2" onClick={() => void refresh()}>
                  Try again
                </button>
              </Alert>
            )}
            {isFirstLoad && <p className={note}>Loading tickets…</p>}
            {list && <TaskNotes list={list} asking={asking} onTryAgain={() => void refresh()} />}
            {list && !isFirstLoad && !list.problem && items.length === 0 && (
              <p className={note}>
                {search.q ? 'No ticket has that.' : 'No tickets here. They show up once the board has some.'}{' '}
                {!search.q && board.can.create && (
                  <button type="button" className="min-tap-44 underline underline-offset-2" onClick={() => setDialog('new')}>
                    Make the first one
                  </button>
                )}
              </p>
            )}
            {items.length > 0 && sections.length === 0 && (
              <p className={note}>
                No ticket matches the filter.{' '}
                <button
                  type="button"
                  className="min-tap-44 underline underline-offset-2"
                  onClick={() => {
                    setWords('')
                    filtered.current = ''
                    go({ ...search, filter: undefined, where: undefined, every: undefined })
                  }}
                >
                  Show all
                </button>
              </p>
            )}
            {search.view === 'order' && sections.length > 0 && isOrderPartial(items, Boolean(list?.truncated)) && (
              <p className="text-sm text-muted-foreground">Not every ticket or dependency is known here, so something can come later than it shows.</p>
            )}
            <TaskGroups
              key={`${board.project} ${board.id} ${search.view} ${search.group}`}
              board={board}
              sections={sections}
              relations={relations}
              folded={folded}
              onFold={fold}
              columns={search.view === 'columns'}
              current={inTab}
              open={open}
              replaces={Boolean(open) && isWide}
              selected={selected}
              canSelect={canSelect}
              onSelect={select}
              onCurrent={setCurrent}
              {...context}
            />
          </div>
          {open && (
            <TaskPanel
              board={board}
              taskKey={open}
              task={task}
              error={taskError}
              tasks={items}
              relations={relations}
              alone={alone}
              lines={typed}
              wish={wish?.key === open ? wish : null}
              save={saveOne}
              onReread={rereadAll}
              onPlan={setPlan}
              onCopyLink={() => void copyLink()}
              onClose={close}
              {...context}
            />
          )}
        </div>
      )}
      {board && !alone && (
        <BulkBar
          key={`${board.project} ${board.id}`}
          board={board}
          tasks={chosen}
          all={shown}
          saveMany={saveAll}
          onAll={() => setSelected(new Set(shown.map((one) => one.key)))}
          onNone={() => setSelected(NONE)}
          onDone={(failed) => setSelected(new Set(failed))}
          onPlan={setPlan}
          onGather={canGather ? gatherThem : undefined}
        />
      )}
      <TaskQuestions asking={question} board={board} isLeaving={isLeaving} />
      <UnsavedTasks lines={typed} drafts={gather ? { ...drafts, [GATHERED]: { ...gather.draft, type: [] } } : drafts} isAsking={question !== null} />
      {board && dialog === 'new' && <NewTaskDialog board={board} tasks={items} draft={drafts[draftAt] ?? {}} onDraft={setDraft} onMade={made} onClose={() => setDialog(null)} />}
      {board && gather && (
        <NewTaskDialog
          // It has to be able to hold them.
          board={{ ...board, fields: board.fields.map((field) => (field.id === 'type' ? { ...field, values: [board.parent], default: board.parent, required: true } : field)) }}
          tasks={items}
          title={`New ${board.parent.toLowerCase()} of ${plural(gather.tasks.length, 'ticket')}`}
          draft={gather.draft}
          // Cancel empties the draft before it closes.
          onDraft={(next) => setGather(Object.keys(next).length > 0 ? { ...gather, draft: next } : null)}
          onMade={({ ticket }) => {
            setGather(null)
            toast({ title: `${ticket.key} is created`, description: 'Now move the tickets into it.' })
            void reread()
            setPlan({ kind: 'move', tasks: gather.tasks, to: ticket })
          }}
          onClose={() => setGather((last) => (last && Object.keys(last.draft).some((id) => id !== 'type') ? { ...last, isLeaving: true } : null))}
        />
      )}
      {gather?.isLeaving && <LoseTextDialog onLeave={() => setGather(null)} onStay={() => setGather({ ...gather, isLeaving: false })} />}
      {board && plan && (
        <PlanDialogs
          wish={plan}
          board={board}
          all={items}
          onChanged={rereadAll}
          onDone={(words) => {
            toast({ title: words })
            setPlan(null)
            setSelected(NONE)
          }}
          onClose={() => setPlan(null)}
        />
      )}
      {dialog === 'keys' && <KeysDialog onClose={() => setDialog(null)} />}
      {start && <LaunchDialog start={start} onClose={() => setStart(null)} />}
    </div>
  )
}
