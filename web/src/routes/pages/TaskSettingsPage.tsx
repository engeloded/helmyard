import { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useBlocker, useNavigate, useRouterState, useSearch } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { Fold } from '@/components/Fold'
import { LeaveDialog, PowerDialog } from '@/components/settings/SettingsNotes'
import { YamlEditor } from '@/components/settings/YamlEditor'
import { BoardFields, fieldId } from '@/components/tasks/settings/BoardFields'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useBoardSettings } from '@/hooks/useBoardSettings'
import { usePageTitle } from '@/hooks/usePageTitle'
import type { BoardRead, TaskProject } from '@/api/tasks'
import { useTaskBoards, useTaskProjects } from '@/hooks/useTasks'
import { joinCommand } from '@/lib/commandLine'
import { commandOf, fieldOfKey, readSettings, withSetting, writeSettings } from '@/lib/tasks/boardSettings'
import { lastProject } from '@/lib/tasks/lastProject'
import { parseTasksSearch } from '@/lib/tasks/search'
import { fieldLook } from '@/lib/tasks/look'
import { useTyped } from '@/lib/tasks/origins'
import { OfProject } from '@/components/tasks/OfProject'
import { cn } from '@/lib/utils'
import { useUnsaved, withinOf } from '@/lib/workspace/edits'
import { useShell } from '../shellContext'

const note = 'py-10 text-center text-sm text-muted-foreground'
const link = 'min-tap-44 underline underline-offset-2'
const banner = 'space-y-2'

/** The input for what is refused, as near to it as there is one. */
function goToSetting(key: string, field: string) {
  const at = [key, key.replace(/\[\d+\]$/, ''), field].map((path) => document.getElementById(fieldId(path))).find(Boolean)
  const input = at?.getAttribute('role') === 'radiogroup' ? (at.querySelector<HTMLElement>('input:checked') ?? at.querySelector<HTMLElement>('input')) : at
  input?.focus()
}

/** The settings of one board. Each board has its own, so that nothing typed moves to another. */
function Settings({ board }: { board: BoardRead }) {
  const { toast } = useShell()
  const state = useBoardSettings(board)
  const { file, text, dirty, fault, theirs, saving } = state
  const settings = useMemo(() => readSettings(text), [text])
  // While the text cannot be read, the fields stay as they were, with what was typed in them.
  const [last, setLast] = useState(settings)
  if (settings && settings !== last) setLast(settings)
  const shown = settings ?? last
  const [broken, setBroken] = useState<ReadonlyMap<string, string>>(new Map())
  const [asksForCommand, setAsksForCommand] = useState(false)
  // A form begins anew after Discard, without what was only half typed in it.
  const [round, setRound] = useState(0)
  const alert = useRef<HTMLDivElement>(null)
  const hasDraft = dirty || broken.size > 0
  const leaving = useBlocker({
    shouldBlockFn: ({ next }) => hasDraft && next.pathname !== '/login',
    enableBeforeUnload: () => hasDraft,
    withResolver: true,
  })
  useUnsaved(hasDraft, useRouterState({ select: (s) => withinOf(s.location.href, ['project', 'board']) }))

  useTyped(() => [
    ...(dirty ? [{ label: `Settings of ${board.id}`, text }] : []),
    // Not in the text yet, as it cannot be read.
    ...[...broken].map(([path, typed]) => ({ label: `Settings of ${board.id}, ${path}`, text: typed })),
  ])

  const command = joinCommand(commandOf(settings))
  const isNewCommand = command !== '' && command !== joinCommand(commandOf(readSettings(file?.text ?? '')))
  const save = async () => {
    const isSaved = await state.save()
    setAsksForCommand(false)
    if (isSaved) toast({ title: 'Settings saved', description: 'An agent that already works with this board has to start its ticket server (MCP) again.' })
    else alert.current?.focus()
  }
  const again = () => setRound((count) => count + 1)
  const goTo = fault && fieldOfKey(settings, fault.key)
  const mark = (path: string, typed: string | null) =>
    setBroken((last) => {
      if ((last.get(path) ?? null) === typed) return last
      const next = new Map(last)
      if (typed === null) next.delete(path)
      else next.set(path, typed)
      return next
    })

  if (state.loadError && !file) {
    return (
      <Alert>
        The settings could not be read: {state.loadError}{' '}
        <button type="button" className={link} onClick={() => void state.load()}>
          Try again
        </button>
      </Alert>
    )
  }
  if (!file) return <p className={note}>Loading the settings…</p>
  if (file.text === null) {
    return (
      <Alert variant="warning" className={banner}>
        <p>{file.withheld ?? file.error?.message}.</p>
        <p>
          The file is <code className="break-all font-mono text-[13px]">{file.file}</code>.
        </p>
      </Alert>
    )
  }
  return (
    <form
      className="space-y-6"
      onSubmit={(event) => {
        event.preventDefault()
        if (!dirty || broken.size > 0 || saving || theirs) return
        if (isNewCommand) setAsksForCommand(true)
        else void save()
      }}
    >
      {hasDraft && (
        <div className="dock dock-floating sticky top-0 z-20 flex flex-wrap items-center justify-end gap-2 rounded-[1.875rem] p-1.5 pl-5 text-sm">
          <p role="status" className="min-w-0 flex-1 basis-32">
            Unsaved changes
          </p>
          <Button
            type="button"
            variant="ghost"
            disabled={saving}
            onClick={() => {
              state.discard()
              again()
            }}
          >
            Discard
          </Button>
          <Button type="submit" disabled={!dirty || saving || broken.size > 0 || theirs !== null || (fault !== null && !fault.again)}>
            {saving ? 'Saving…' : 'Save'}
          </Button>
        </div>
      )}
      <div ref={alert} tabIndex={-1} className="space-y-4 outline-none empty:hidden">
        {theirs && (
          <Alert variant="warning" className={banner}>
            <p>The file was changed since you opened it, so nothing was saved. What you typed is still here.</p>
            {theirs.text !== null && <Fold label="The file as it is now">{() => <YamlEditor label="The file as it is now" text={theirs.text!} problems={[]} readOnly />}</Fold>}
            <div className="flex flex-wrap gap-2 text-foreground">
              <Button type="button" variant="outline" size="sm" className="min-tap-44" onClick={() => { state.useTheirs(); again() }}>
                Take the file, drop my changes
              </Button>
              {theirs.text !== null && (
                <Button type="button" variant="outline" size="sm" className="min-tap-44" onClick={state.keepMine}>
                  Keep my text
                </Button>
              )}
            </div>
          </Alert>
        )}
        {fault && !theirs && (
          <Alert variant="destructive" className={banner}>
            <p>
              {fault.again ? 'The daemon could not take this just now. You can save again. ' : dirty ? 'This cannot be saved yet. ' : 'The board cannot be used with these settings. '}
              {fault.key && <code className="font-mono text-[13px]">{fault.key}: </code>}
              {fault.message}
            </p>
            {goTo && (
              <button type="button" className={link} onClick={() => goToSetting(fault.key, goTo)}>
                Go to it
              </button>
            )}
          </Alert>
        )}
      </div>
      <fieldset key={round} disabled={saving} className="min-w-0 space-y-6">
        {!settings && <p className={note}>The fields cannot read the text as it stands. Correct it below.</p>}
        {shown && (
          <fieldset disabled={!settings} className="min-w-0 space-y-6 disabled:opacity-60">
            <BoardFields name={board.id} settings={shown} fixed={file.fixed} fault={fault} onSet={(path, next) => state.change(writeSettings(withSetting(shown, path, next)))} onBroken={mark} />
          </fieldset>
        )}
        <section aria-label="As text" className="space-y-2">
          <div className="px-1.5">
            <h2 className="text-sm font-semibold">As text</h2>
            <p className="break-words text-xs text-muted-foreground">
              The same settings, as they are in <code className="break-all font-mono">{file.file}</code>.
            </p>
          </div>
          <YamlEditor label="Settings as text" text={text} problems={[]} onChange={state.change} />
        </section>
      </fieldset>
      {asksForCommand && <PowerDialog about="This runs on the machine, as you, when test labels are looked up:" powers={[{ what: 'Tests are looked up by', is: command }]} saveLabel="Save" saving={saving} onSave={() => void save()} onClose={() => setAsksForCommand(false)} />}
      {leaving.status === 'blocked' && <LeaveDialog onLeave={leaving.proceed} onStay={leaving.reset} />}
    </form>
  )
}

/** The settings of the boards that have some. The address has the project and the board. */
export function TaskSettingsPage() {
  const address = useSearch({ strict: false }) as Record<string, unknown>
  const { project: wantedProject, board: wanted } = parseTasksSearch(address)
  const all = useTaskProjects()
  const projects = all.projects?.filter(({ source }) => source.id === 'builtin')
  const [last] = useState(lastProject)
  // A board without its project can be in several, and is then not guessed.
  const isVague = !wantedProject && Boolean(wanted) && (projects?.length ?? 0) > 1
  const project = wantedProject ? projects?.find(({ name }) => name === wantedProject) : isVague ? undefined : (projects?.find(({ name }) => name === last) ?? projects?.[0])
  return (
    <OfProject name={project?.name} board={wanted}>
      <Boards all={all} projects={projects} project={project} wantedProject={wantedProject} wanted={wanted} isVague={isVague} />
    </OfProject>
  )
}

interface BoardsProps {
  all: ReturnType<typeof useTaskProjects>
  /** Those with such boards. */
  projects?: TaskProject[]
  project?: TaskProject
  /** What the address names. */
  wantedProject?: string
  wanted?: string
  isVague: boolean
}

function Boards({ all, projects, project, wantedProject, wanted, isVague }: BoardsProps) {
  const navigate = useNavigate()
  const { snapshot } = useShell()
  const { told, error: boardsError, again: againBoards } = useTaskBoards(project?.name, String(snapshot?.tickets_updated_at))
  const error = projects ? boardsError : all.error
  const again = projects ? againBoards : all.again
  const boards = told?.boards.filter((one) => one.settings) ?? []
  const board = wanted ? boards.find((one) => one.id === wanted) : undefined
  // The address names the board from the start, so that a new one in the list never takes its place.
  const named = project?.name
  const first = boards[0]?.id
  useEffect(() => {
    if (!wanted && named && first) void navigate({ to: '/tasks/settings', search: { project: named, board: first }, replace: true })
  }, [wanted, named, first, navigate])
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => heading.current?.focus({ preventScroll: true }), [])
  usePageTitle(board ? `${board.name} · Board settings` : 'Board settings')
  return (
    <div className="mx-auto max-w-4xl space-y-5">
      <header className="space-y-2">
        <Link to="/tasks" search={board ? { project: board.project, board: board.id } : {}} className="-ml-1 inline-flex min-h-11 items-center gap-1 rounded-full pr-3 text-sm font-medium text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
          <ChevronLeft aria-hidden="true" className="h-4 w-4" />
          Tasks
        </Link>
        <div className="flex flex-wrap items-center gap-3">
          <h1 ref={heading} tabIndex={-1} className="text-[1.75rem] font-display font-normal leading-[1.08] tracking-[-0.02em] outline-none md:text-[2.625rem]">
            Board settings
          </h1>
          {projects && projects.length > 1 && (
            <select aria-label="Project" className={cn(fieldLook, 'w-auto max-w-[14rem] py-1.5')} value={named ?? ''} onChange={(event) => void navigate({ to: '/tasks/settings', search: { project: event.target.value, ...(isVague && { board: wanted }) } })}>
              {!project && <option value="">Choose a project</option>}
              {projects.map(({ name }) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          )}
          {boards.length > 1 ? (
            <select aria-label="Board" className={cn(fieldLook, 'w-auto max-w-[14rem] py-1.5')} value={board?.id ?? ''} onChange={(event) => void navigate({ to: '/tasks/settings', search: { project: named, board: event.target.value } })}>
              {!board && <option value="">Choose a board</option>}
              {boards.map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name}
                </option>
              ))}
            </select>
          ) : (
            board && <span className="text-sm text-muted-foreground">{board.name}</span>
          )}
        </div>
        <p className="text-sm text-muted-foreground">
          Where tickets come from, and whether starting a session moves its ticket, is set for each project under{' '}
          <Link to="/settings/$section" params={{ section: 'projects' }} className={cn(link, 'text-foreground')}>
            Settings, Projects
          </Link>
          .
        </p>
      </header>
      {error && !(projects && told) && (
        <Alert>
          The boards could not be read: {error}{' '}
          <button type="button" className={link} onClick={() => void again()}>
            Try again
          </button>
        </Alert>
      )}
      {!error && (!projects || (project && !told)) && <p className={note}>Loading…</p>}
      {projects?.length === 0 && <p className={note}>No board here has settings of its own.</p>}
      {projects && projects.length > 0 && !project && <p className={note}>{isVague ? 'Several projects have boards. Choose the one that is meant.' : all.projects?.some(({ name }) => name === wantedProject) ? 'This project has no boards with settings of their own.' : 'There is no project of that name.'}</p>}
      {told && boards.length === 0 && <p className={note}>No board here has settings of its own.</p>}
      {told && boards.length > 0 && wanted && !board && <p className={note}>There is no board of that name.</p>}
      {board && <Settings key={JSON.stringify([board.project, board.id])} board={board} />}
    </div>
  )
}
