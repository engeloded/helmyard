import { useState, type ReactNode } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { LoaderCircle } from 'lucide-react'
import { EditorSetup } from '@/components/editor/EditorSetup'
import { BrowserRuntimeCard } from '@/components/browser/BrowserRuntimeCard'
import { AgentHooks } from '@/components/setup/AgentHooks'
import { AgentsStep } from '@/components/setup/AgentsStep'
import { AlertsStep } from '@/components/setup/AlertsStep'
import { DevicesStep } from '@/components/setup/DevicesStep'
import { MachineStep } from '@/components/setup/MachineStep'
import { SetupField } from '@/components/setup/SetupField'
import { FolderStep, type WrongFolders } from '@/components/setup/FolderStep'
import { NetworkWarning } from '@/components/settings/NetworkWarning'
import { TasksStep } from '@/components/setup/TasksStep'
import { RecoveryStep } from '@/components/setup/RecoveryStep'
import { Button } from '@/components/ui/button'
import type { RemoteWay } from '@/api/remote'
import { getFolders, getRemote } from '@/api/client'
import { useAsked } from '@/components/remote/useAsked'
import { APIError } from '@/api/types'
import { useAgentHooks } from '@/hooks/useAgentHooks'
import { useFolderChoices } from '@/hooks/useFolderChoices'
import { useEditorSetup } from '@/hooks/useEditorSetup'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useSetup, type Outcome } from '@/hooks/useSetup'
import { useTasksSetup } from '@/hooks/useTasksSetup'
import { errorMessage } from '@/lib/errorMessage'
import { isLoopback, writeListen } from '@/lib/listen'
import { applyDraft, hasOldTasks, isJiraUntouched, isWrapperEmpty, wrongDraft, wrongTasks } from '@/lib/setupText'
import { Alert } from '@/components/ui/alert'

const WAY_NAMES: Record<RemoteWay, string> = { tailscale: 'Tailscale', cloudflare: 'Cloudflare', other: 'your own https address' }

function Result({ outcome, look, way }: { outcome: Outcome; look: string; way: RemoteWay | '' }) {
  const command = (text: string) => <code className="break-all font-mono text-foreground">{text}</code>
  // Said where this page does not go on by itself.
  const then = way && ` Then set up ${WAY_NAMES[way]} under Settings > Remote access.`
  switch (outcome.kind) {
    case 'restarting':
      return (
        <p role="status" data-restarting className="flex items-center gap-2 font-medium">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 animate-spin" />
          SessionBay restarts. This page goes on by itself. The sessions keep running.
        </p>
      )
    case 'moved':
      return (
        <p role="status" data-restarting>
          <strong className="font-semibold">Saved. SessionBay moves to port {outcome.port}, so this page ends here.</strong> Run {command('sessionbay login')} on the machine and open the link it prints.{then}
        </p>
      )
    case 'by-hand':
      return (
        <p role="status" className="break-words">
          <strong className="font-semibold">Saved, but not in force yet.</strong> Restart it yourself: {outcome.how}.{then}
        </p>
      )
    case 'late':
      return (
        <p role="alert">
          <strong className="font-semibold">SessionBay has not come back.</strong> Look at it on the machine: {command(look)}. The old configuration is kept beside the new one.
        </p>
      )
  }
}

/** The folders that the daemon cannot use, each with why. One it could not look at is left out. */
async function wrongFolders(folders: string[]): Promise<WrongFolders> {
  const looked = await Promise.all(
    folders.map((folder) =>
      getFolders(folder, false).then(
        () => [],
        (error: unknown) => (error instanceof APIError && [400, 403, 404].includes(error.status) ? [[folder, error.message]] : []),
      ),
    ),
  )
  return Object.fromEntries(looked.flat())
}

/** The setup of a new install. Each step can be passed over, and the Settings lead back here. */
export function SetupPage() {
  const navigate = useNavigate()
  const [way, setWay] = useState<RemoteWay | ''>('')
  const remote = useAsked(getRemote, false)
  const goHome = () => void navigate({ to: '/' })
  const setup = useSetup(() => (way ? void navigate({ to: '/settings/$section', params: { section: 'remote' }, state: { remoteWay: way } }) : goHome()), goHome)
  const hooks = useAgentHooks()
  const home = useFolderChoices()?.find((one) => one.home)?.path
  const editor = useEditorSetup()
  const hasEditor = editor.setup?.supported ?? false
  const steps = ['Agents', 'Permissions', 'Projects', 'Tasks', 'Alerts', 'After a reboot', hasEditor ? 'Hooks and VS Code' : 'Hooks', 'This machine', 'Other devices', 'Finish']
  const [step, setStep] = useState(0)
  const [badFolders, setBadFolders] = useState<WrongFolders>({})
  const [looking, setLooking] = useState(false)
  const name = steps[step]
  usePageTitle('Setup')
  const { info, file, settings, draft, setDraft, failure, saving, outcome } = setup
  const engine = useTasksSetup(draft?.projects.some((one) => one.tasks.mode === 'builtin' || (name === 'Tasks' && one.name !== '' && one.folder !== '')) ?? false)

  let body: ReactNode = <p className="py-10 text-center text-muted-foreground">Looking around…</p>
  let wrong = ''
  if (file && !settings) {
    body = <p className="break-words">The configuration cannot be changed from here: {file.withheld ?? 'it is not valid'}. Its file is {file.path}. The Settings say more.</p>
    wrong = 'unusable'
  } else if (info && file && settings && draft) {
    wrong = wrongDraft(draft, settings.agents.map((agent) => agent.name), home) || (name === 'Tasks' || name === 'Finish' ? wrongTasks(draft) : '')
    const fields = file.fields
    const hooksDone = hooks.items && hooks.items.length > 0 && hooks.items.every((item) => item.state === 'ok')
    if (name === 'Agents') {
      body = <AgentsStep info={info} settings={settings} fields={fields} draft={draft} onChange={setDraft} />
    } else if (name === 'Permissions') {
      body = <SetupField fields={fields} path="permissions" value={draft.permissions} onSet={(next) => setDraft({ ...draft, permissions: String(next) })} />
    } else if (name === 'Projects') {
      body = <FolderStep draft={draft} onChange={setDraft} wrong={badFolders} />
    } else if (name === 'Tasks') {
      body = <TasksStep fields={info.jira_fields} draft={draft} onChange={setDraft} was={settings.projects} engine={engine} hasOldBlock={hasOldTasks(file.text)} />
    } else if (name === 'Alerts') {
      body = (
        <AlertsStep
          fields={fields}
          draft={draft}
          onChange={setDraft}
          origins={settings.allowed_origins}
          remote={file.remote_origin}
          listen={info.listen.by === '' ? writeListen(draft.listen) : info.listen.address}
          text={() => applyDraft(file.text, settings, draft, info).text}
        />
      )
    } else if (name === 'After a reboot') {
      body = <RecoveryStep draft={draft} onChange={setDraft} />
    } else if (name.startsWith('Hooks')) {
      body = (
        <div className="space-y-5">
          {!hooks.items && !hooks.failure && <p className="text-muted-foreground">Looking at the hooks…</p>}
          <AgentHooks hooks={hooks} />
          {hooksDone && <p>The hooks are in place, so SessionBay can tell when an agent needs you.</p>}
          {hasEditor && <EditorSetup editor={editor} />}
          <BrowserRuntimeCard />
        </div>
      )
    } else if (name === 'This machine') {
      body = <MachineStep info={info} fields={fields} draft={draft} onChange={setDraft} />
    } else if (name === 'Other devices') {
      body = <DevicesStep status={remote.data} failure={remote.failure?.says} way={way} onChange={setWay} />
    } else {
      let changes: { what: string; is: string }[] = []
      try {
        if (!wrong) changes = applyDraft(file.text, settings, draft, info).changes
      } catch (error) {
        wrong = errorMessage(error)
      }
      body = (
        <div className="space-y-3">
          {changes.length === 0 && !wrong && <p>{file.restart.needed ? 'The configuration is saved, but not in force yet. Finish restarts SessionBay.' : 'Nothing changes in the configuration.'}</p>}
          {changes.length > 0 && (
            <>
              <p className="break-words">
                This is written to <code className="break-all font-mono text-[13px]">{file.path}</code>, and SessionBay restarts. The sessions keep running.
              </p>
              <ul className="space-y-2">
                {changes.map(({ what, is }) => (
                  <li key={what}>
                    <span className="text-muted-foreground">{what}</span>
                    <code className="mt-0.5 block break-all rounded-lg bg-muted px-3 py-2 font-mono text-[13px]">{is}</code>
                  </li>
                ))}
              </ul>
              {info.listen.by === '' && !isLoopback(draft.listen.host) && <NetworkWarning />}
            </>
          )}
          {way && <p className="font-medium">Then: set up {WAY_NAMES[way]}</p>}
        </div>
      )
    }
  }

  const isUntouched = draft !== null && ((name === 'Agents' && isWrapperEmpty(draft)) || (name === 'Tasks' && isJiraUntouched(draft)))
  // Chosen but not there, it would leave a Tasks page that only fails. Who has it already can go on.
  const hadEngine = (project: string) => settings?.projects.some((one) => one.name === project && one.tasks?.mode === 'builtin')
  const needsEngine = (name === 'Tasks' || name === 'Finish') && !engine.isUsable && (draft?.projects.some((one) => one.tasks.mode === 'builtin' && !hadEngine(one.name)) ?? false)
  const isLast = step === steps.length - 1
  // A wrapper is checked where it is typed: the daemon takes no agent whose program it cannot find.
  const next = async () => {
    // One that was warned of is kept when the user goes on.
    const folders = name === 'Projects' ? (draft?.projects ?? []).flatMap(({ folder, folders }) => [folder, ...folders]).filter((folder) => folder !== '' && !badFolders[folder]) : []
    if (folders.length > 0) {
      setLooking(true)
      const found = await wrongFolders(folders)
      setLooking(false)
      if (Object.keys(found).length > 0) return setBadFolders({ ...badFolders, ...found })
    }
    const isChecked = (name === 'Agents' && draft?.wrapper) || (name === 'Tasks' && draft?.projects.some(({ tasks }) => tasks.mode !== 'off'))
    if (!isChecked || (await setup.check(name === 'Tasks'))) setStep(step + 1)
  }
  // Finishing restarts the daemon, which would cut the install off.
  const editorBusy = editor.setup?.supported === true && editor.setup.job?.running === true
  return (
    <div className="mx-auto max-w-2xl space-y-5">
      <h1 className="text-[1.75rem] font-display font-normal leading-[1.08] tracking-[-0.02em] md:pt-2 md:text-[2.625rem]">Setup</h1>
      <ol aria-label="Steps" className="flex flex-wrap gap-x-4 gap-y-1 px-1.5 text-sm text-muted-foreground">
        {steps.map((name, i) => (
          <li key={name} aria-current={i === step ? 'step' : undefined} className="max-md:hidden max-md:aria-[current]:list-item aria-[current]:font-semibold aria-[current]:text-foreground">
            {i === step && <span className="md:hidden">Step {i + 1} of {steps.length}: </span>}
            <span className="max-md:hidden">{i + 1}. </span>
            {name}
          </li>
        ))}
      </ol>
      <section aria-label={name} className="glass rounded-[1.375rem] p-4 text-sm md:p-6">
        {outcome ? <Result outcome={outcome} look={file?.restart.look ?? 'sessionbay doctor'} way={way} /> : (
          // What is being looked at does not change meanwhile.
          <fieldset disabled={saving || looking} className="contents">{body}</fieldset>
        )}
      </section>
      {(failure || (wrong && wrong !== 'unusable' && !isUntouched)) && !outcome && (
        <Alert className="space-y-2">
          <p>{failure ?? wrong}</p>
          {!file && (
            <Button variant="outline" size="sm" className="text-foreground" onClick={() => void setup.load()}>
              Try again
            </Button>
          )}
        </Alert>
      )}
      {!outcome && (
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="ghost" onClick={() => void setup.skip()} disabled={saving}>
            Skip the setup
          </Button>
          <span className="flex-1" />
          {step > 0 && (
            <Button variant="outline" onClick={() => setStep(step - 1)} disabled={saving}>
              Back
            </Button>
          )}
          {isLast ? (
            <Button onClick={() => void setup.finish()} disabled={saving || editorBusy || engine.isWorking || needsEngine || wrong !== '' || !draft}>
              {saving ? 'Saving…' : 'Finish'}
            </Button>
          ) : (
            <Button onClick={() => void next()} disabled={saving || looking || !draft || wrong !== '' || needsEngine}>
              Next
            </Button>
          )}
        </div>
      )}
      {!outcome && isLast && editorBusy && <p className="px-1.5 text-sm text-muted-foreground">You can finish once VS Code is done, since SessionBay may restart then.</p>}
      {!outcome && isLast && needsEngine && !engine.isWorking && <p className="px-1.5 text-sm text-muted-foreground">SessionBay Tasks is not ready yet. Go back to Tasks to install it, or choose something else there.</p>}
      {!outcome && isLast && engine.isWorking && <p className="px-1.5 text-sm text-muted-foreground">You can finish once SessionBay Tasks is installed, since SessionBay restarts then.</p>}
    </div>
  )
}
