import { Link } from '@tanstack/react-router'
import type { SetupSettings } from '@/api/setup'
import type { ConfigField } from '@/api/types'
import { inputClass } from '@/components/settings/inputClass'
import { Alert } from '@/components/ui/alert'
import type { useTasksSetup } from '@/hooks/useTasksSetup'
import { boundToSite, choiceOf, isJiraEmpty, leftLogin, withSite, type Draft, type ProjectDraft, type TasksChoice, type TasksMode } from '@/lib/setupText'
import { ENGINE_CARD, EngineSetup } from './EngineSetup'
import { SetupField } from './SetupField'

const WHY = 'setup-tasks-why'
const NAMES: Record<TasksMode, string> = { off: 'No tasks', jira: 'Jira', builtin: 'SessionBay Tasks', github: 'GitHub Issues' }

const ABOUT: { mode: TasksMode; about: string }[] = [
  { mode: 'jira', about: 'the tickets of your Jira Cloud, on a Tasks page here. You need an API token.' },
  { mode: 'builtin', about: 'boards on this machine, for you and your agents. You install it below, if you want it.' },
  { mode: 'off', about: 'no tickets, and nothing is asked or installed.' },
]

interface Props {
  /** What needs to be known of Jira. */
  fields: ConfigField[]
  draft: Draft
  onChange: (next: Draft) => void
  /** The projects as they are in force. */
  was: SetupSettings['projects']
  engine: ReturnType<typeof useTasksSetup>
  /** The file still has the one block of tickets for the whole app. */
  hasOldBlock?: boolean
}

/** The command that makes a project's board. A word that a shell could take apart is left for the user to fill in. */
const boardCommand = ({ name, folder }: ProjectDraft) => {
  const board = name.toLowerCase()
  const prefix = /^[A-Z][A-Z0-9]{0,15}$/.test(name) ? ` --prefix ${name}` : ''
  // A board of files would need a Git repository, and not every project is one.
  return `sessionbay taskctl project add ${/^[a-z0-9][a-z0-9_-]*$/.test(board) ? board : 'NAME'} --root ${/^[\w~./-]+$/.test(folder) ? folder : 'FOLDER'}${prefix} --database`
}

/** How the user manages the tasks of each project. */
export function TasksStep({ fields, draft, onChange, was, engine, hasOldBlock = false }: Props) {
  const projects = draft.projects.filter(({ name, folder }) => name !== '' && folder !== '')
  const before = (name: string) => was.find((one) => one.name === name)?.tasks?.mode ?? 'off'
  const set = (at: ProjectDraft, change: Partial<TasksChoice>) => onChange({ ...draft, projects: draft.projects.map((one) => (one === at ? { ...one, tasks: { ...one.tasks, ...change } } : one)) })
  const choose = (at: ProjectDraft, mode: TasksMode) => {
    // Most people have one Jira, so what another project has of it is filled in.
    const other = mode === 'jira' && isJiraEmpty({ ...at.tasks, mode }) ? projects.find(({ tasks }) => tasks.mode === 'jira' && tasks.site)?.tasks : undefined
    set(at, other ? { ...other, mode } : { mode })
  }
  const field = (at: ProjectDraft, key: 'site' | 'email' | 'cloudId' | 'token', name: string) => {
    const path = fields.find((one) => one.path.endsWith(`tasks.${name}`))?.path ?? ''
    return <SetupField id={`setup-${at.name}-${name}`} fields={fields} path={path} value={at.tasks[key] ?? null} onSet={(next) => {
      const text = typeof next === 'string' ? next.trim() : ''
      if (key === 'site') return set(at, withSite(at.tasks, text, [...projects.filter((one) => one !== at).map(({ tasks }) => tasks), ...was.map(({ tasks }) => choiceOf(tasks))]))
      // A login that is entered when the site is there is for that site.
      set(at, boundToSite({ ...at.tasks, [key]: key === 'token' ? (next ?? undefined) : text }))
    }} />
  }
  const isLeft = projects.some(({ name, tasks }) => before(name) === 'builtin' && tasks.mode !== 'builtin')
  const own = projects.filter(({ tasks }) => tasks.mode === 'builtin')
  return (
    <div className="space-y-5 text-sm">
      <div className="space-y-2">
        <p className="font-medium">How do you want to manage tasks?</p>
        <p className="text-muted-foreground">Each project has its own tickets.</p>
        <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
          {ABOUT.map(({ mode, about }) => (
            <li key={mode}>
              <span className="font-medium text-foreground">{NAMES[mode]}</span>: {about}
            </li>
          ))}
        </ul>
      </div>
      {hasOldBlock && (
        <Alert variant="warning">
          Tickets belong to a project now. The <code className="font-mono">tasks:</code> block at the top of your configuration does nothing, and its login is no longer used.
        </Alert>
      )}
      {projects.length === 0 && <p>Tickets belong to a project. To have some, go back and add a project with its folder. Without one there are no tasks.</p>}
      {projects.length > 0 && engine.why && (
        <div>
          <p id={WHY} className="break-words text-muted-foreground">
            SessionBay Tasks cannot be chosen yet: {engine.why}
          </p>
          <button type="button" className="min-tap-44 font-medium text-foreground underline underline-offset-2" onClick={() => document.getElementById(ENGINE_CARD)?.scrollIntoView?.({ block: 'start' })}>
            Go to its install
          </button>
        </div>
      )}
      {projects.map((project) => {
        const { name, folder, tasks } = project
        return (
          <div key={name} role="group" aria-label={name} className="space-y-4">
            <label className="block space-y-1">
              <span className="font-medium">Tasks of {name}</span>
              <span className="block break-all text-xs text-muted-foreground">{folder}</span>
              <select className={inputClass} aria-label={`Tasks of ${name}`} aria-describedby={engine.why ? WHY : undefined} value={tasks.mode} onChange={(e) => choose(project, e.target.value as TasksMode)}>
                {(['off', 'jira', 'builtin', 'github'] as const).filter((mode) => mode !== 'github' || before(name) === 'github').map((mode) => (
                  // Who has it keeps it, also while it does not start.
                  <option key={mode} value={mode} disabled={mode === 'builtin' && engine.why !== '' && tasks.mode !== 'builtin' && before(name) !== 'builtin'}>
                    {NAMES[mode]}
                  </option>
                ))}
              </select>
            </label>
            {tasks.mode === 'jira' && (
              <>
                <div onBlur={() => set(project, boundToSite(tasks))}>{field(project, 'site', 'site')}</div>
                {leftLogin(tasks) && <p role="status">{leftLogin(tasks)}</p>}
                {field(project, 'email', 'email')}
                {field(project, 'token', 'token')}
                {field(project, 'cloudId', 'cloud_id')}
                {isJiraEmpty(tasks) && <p className="text-muted-foreground">Fill in the site, the email and where the token is to go on.</p>}
              </>
            )}
          </div>
        )
      })}
      {projects.length > 0 && (
        <p className="text-muted-foreground">
          For GitHub Issues, choose it after the setup in{' '}
          <Link to="/settings/$section" params={{ section: 'projects' }} target="_blank" className="font-medium text-foreground underline underline-offset-2">
            Settings, Projects
          </Link>
          , or in the configuration file.
        </p>
      )}
      {projects.length > 0 && (
        <section id={ENGINE_CARD} aria-label="SessionBay Tasks" className="scroll-mt-4 space-y-2 rounded-xl border border-border p-4">
          <h3 className="font-medium">SessionBay Tasks</h3>
          <EngineSetup engine={engine} commands={own.map(boardCommand)} />
        </section>
      )}
      {isLeft && <p className="text-muted-foreground">Boards and tickets stay on this machine, for when you choose SessionBay Tasks again. A change that is being sent to Git right now is still sent.</p>}
      <p className="text-muted-foreground">You can change this later: the Settings lead back to this setup.</p>
    </div>
  )
}
