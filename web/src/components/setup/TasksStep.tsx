import type { ReactNode } from 'react'
import type { ConfigField } from '@/api/types'
import type { useTasksSetup } from '@/hooks/useTasksSetup'
import type { Value } from '@/lib/config/configText'
import { isJiraEmpty, type Draft, type TasksMode } from '@/lib/setupText'
import { EngineSetup } from './EngineSetup'
import { SetupField } from './SetupField'

const CHOICES: { value: TasksMode; name: string; about: string }[] = [
  { value: 'jira', name: 'Jira', about: 'The tickets of your Jira Cloud on a Tasks page here. You need an API token.' },
  { value: 'builtin', name: 'Helmyard Tasks', about: 'Boards on this machine, one for each project, for you and your agents.' },
  { value: 'github', name: 'GitHub Issues', about: 'As it is set now.' },
  { value: 'off', name: 'No tasks', about: 'There is no Tasks page, and nothing is asked or installed.' },
]

interface Props {
  /** What needs to be known of Jira. */
  fields: ConfigField[]
  draft: Draft
  onChange: (next: Draft) => void
  /** What is in force. */
  was: TasksMode
  /** Whether the file turns on the command line of Helmyard Tasks. */
  hasCommand: boolean
  engine: ReturnType<typeof useTasksSetup>
}

/** How the user manages tasks. */
export function TasksStep({ fields, draft, onChange, was, hasCommand, engine }: Props) {
  const { tasks } = draft
  const set = (change: Partial<Draft['tasks']>) => onChange({ ...draft, tasks: { ...tasks, ...change } })
  const text = (key: 'site' | 'email' | 'cloudId', path: string) => (
    <SetupField fields={fields} path={path} value={tasks[key]} onSet={(next: Value | undefined) => set({ [key]: typeof next === 'string' ? next.trim() : '' })} />
  )
  const notes: ReactNode[] = []
  if (was === 'builtin' && tasks.mode !== 'builtin') notes.push('Your boards and tickets stay on this machine, for when you choose Helmyard Tasks again. A change that is being sent to Git right now is still sent.')
  if (was === 'off' && tasks.mode === 'off' && hasCommand) notes.push('The configuration turns on the command line of Helmyard Tasks. That stays as it is.')
  return (
    <div className="space-y-4 text-sm">
      <fieldset className="space-y-2">
        <legend className="font-medium">How do you want to manage tasks?</legend>
        {CHOICES.filter(({ value }) => value !== 'github' || was === 'github').map(({ value, name, about }) => (
          <label key={value} className="flex min-h-11 cursor-pointer items-start gap-3 rounded-2xl border border-input bg-background/60 px-3.5 py-2.5 has-[:checked]:border-primary has-[:checked]:bg-accent/60">
            <input type="radio" name="tasks" className="mt-0.5 h-4 w-4 shrink-0 accent-[hsl(var(--primary))]" checked={tasks.mode === value} onChange={() => set({ mode: value })} />
            <span className="min-w-0">
              <span className="block font-medium">
                {name}
                {value !== 'off' && ' (experimental)'}
              </span>
              <span className="block text-xs text-muted-foreground">{about}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {tasks.mode === 'jira' && (
        <div role="group" aria-label="Jira" className="space-y-4">
          {text('site', 'tasks.site')}
          {text('email', 'tasks.email')}
          <SetupField fields={fields} path="tasks.token" value={tasks.token ?? null} onSet={(token) => set({ token: token ?? undefined })} />
          {text('cloudId', 'tasks.cloud_id')}
          {isJiraEmpty(draft) && <p className="text-muted-foreground">Fill in the site, the email and where the token is to go on.</p>}
        </div>
      )}
      {tasks.mode === 'builtin' && <EngineSetup engine={engine} />}
      {notes.map((note, i) => (
        <p key={i} className="text-muted-foreground">
          {note}
        </p>
      ))}
      <p className="text-muted-foreground">You can change this later: the Settings lead back to this setup.</p>
    </div>
  )
}
