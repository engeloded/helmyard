import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { Bot, RotateCcw, SquareTerminal } from 'lucide-react'
import { AgentModelSelect, OWN_CHOICE, type ModelChoice } from '@/components/AgentModelSelect'
import { DialogError } from '@/components/DialogError'
import { FolderField } from '@/components/FolderField'
import { GroupField } from '@/components/GroupField'
import { PromptNotes, RunningNote } from '@/components/TicketStartNotes'
import { ServerSelect } from '@/components/ServerSelect'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { launchSession } from '@/api/client'
import { startedTask } from '@/api/tasks'
import { useTyped, watched } from '@/lib/tasks/origins'
import { APIError, type ActionPrompt, type PermissionMode } from '@/api/types'
import { useActionPrompt, type TicketStart } from '@/hooks/useActionPrompt'
import { useAgentsOf } from '@/hooks/useAgentsOf'
import { useDialogAction } from '@/hooks/useDialogAction'
import { useFolderChoices } from '@/hooks/useFolderChoices'
import { errorMessage } from '@/lib/errorMessage'
import { projectNames, useProjectFilter } from '@/hooks/useServerFilter'
import { AUTOMATIC, groupChoices, groupError, joinOf, NEW_GROUP } from '@/lib/groups'
import { passFocus } from '@/lib/passFocus'
import { modeFor, modesOf, modeWords } from '@/lib/permissionModes'
import { NO_PROJECT } from '@/lib/sessionOrder'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

const fieldClass =
  'min-tap-44 w-full rounded-lg border border-input bg-background px-3 py-2 text-sm text-foreground placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

/** Where a shell opens, and the ticket or the group it belongs to. */
export interface ShellStart {
  /** The server that has the folder, '' or none for this one. */
  server?: string
  cwd?: string
  ticket_key?: string
  group?: string
}

/** Chooses between an agent and only a shell. */
function KindSwitch({ shell, onShell }: { shell: boolean; onShell: (shell: boolean) => void }) {
  const kinds = [
    { label: 'Agent', icon: Bot, on: !shell, value: false },
    { label: 'Shell', icon: SquareTerminal, on: shell, value: true },
  ]
  return (
    <div role="group" aria-label="What to start" className="grid grid-cols-2 rounded-full border border-input bg-card/80 p-0.5">
      {kinds.map(({ label, icon: Icon, on, value }) => (
        <button
          key={label}
          type="button"
          aria-pressed={on}
          onClick={() => onShell(value)}
          className={cn(
            'min-tap-44 inline-flex h-9 items-center justify-center gap-2 rounded-full text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            on ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
          )}
        >
          <Icon aria-hidden="true" className="h-4 w-4" />
          {label}
        </button>
      ))}
    </div>
  )
}

function Field({ label, children }: { label: string; children: (id: string) => ReactNode }) {
  const id = useId()
  return (
    <div className="space-y-1">
      <label htmlFor={id} className="text-xs text-muted-foreground">
        {label}
      </label>
      {children(id)}
    </div>
  )
}

const CHOICES_WAIT_MS = 1000

/** Whether `place` was waited for too long. It stays so when the wait ends after that. */
function useLate(place: string, waiting: boolean) {
  const [late, setLate] = useState<string | null>(null)
  useEffect(() => {
    if (!waiting) return
    const timer = setTimeout(() => setLate(place), CHOICES_WAIT_MS)
    return () => clearTimeout(timer)
  }, [place, waiting])
  return late === place
}

/** LaunchDialog starts a new session with one of the configured agents, or only a shell. With `start`
 *  it starts an action of a ticket: the daemon fills the fields in and the user may change them. With
 *  `shell` it opens on the shell, in that place, and else on `server`, in `group` of it. */
export function LaunchDialog({ onClose, start, shell, server: first = '', group = '', returnFocus }: { onClose: () => void; start?: TicketStart; shell?: ShellStart; server?: string; group?: string; returnFocus?: string }) {
  const navigate = useNavigate()
  const { healthz, openResume, snapshot, servers = [], toast } = useShell()
  const [server, setServer] = useState(shell?.server ?? first)
  const [asShell, setAsShell] = useState(Boolean(shell))
  const [ownGroup, setOwnGroup] = useState({ ...AUTOMATIC, key: group })
  const { agents, error: loadError } = useAgentsOf(server)
  // null until the user chooses, so that these follow the daemon's answers, however late.
  const [ownAgent, setOwnAgent] = useState<string | null>(null)
  const [ownModel, setOwnModel] = useState<(ModelChoice & { agent?: string }) | null>(null)
  const [ownMode, setOwnMode] = useState<PermissionMode | null>(null)
  const [ownFolder, setOwnFolder] = useState<string | null>(null)
  const [ownName, setName] = useState<string | null>(null)
  // With the answer that the edited text came from, null when it was typed before any.
  const [edited, setEdited] = useState<{ text: string; from: ActionPrompt | null } | null>(null)
  /** The session that a failed start left behind: another try would make a second one. */
  const [leftBehind, setLeftBehind] = useState('')
  const choices = useFolderChoices(server)
  const promptRef = useRef<HTMLTextAreaElement>(null)
  const { pending, error, clearError, run, onOpenChange } = useDialogAction(onClose)

  useTyped(() =>
    start
      ? Object.entries({ Prompt: edited?.text, Name: ownName, Folder: ownFolder }).map(([what, text]) => ({ project: start.board.project, board: start.board.id, label: `${what} for ${start.ticket.key}`, text: text ?? '' }))
      : [],
  )

  const items = agents ? [...agents.items].sort((a, b) => Number(b.name === agents.default) - Number(a.name === agents.default)) : []
  const filled = useActionPrompt(start)
  const agent = items.find((a) => a.name === (ownAgent ?? filled.answer?.agent)) ?? items[0]
  // The daemon's answer can change the agent too, and a model is of one agent.
  const { model, effort } = ownModel && ownModel.agent === agent?.name ? ownModel : OWN_CHOICE
  const mode = modeFor(agent?.harness, ownMode ?? agents?.permission_mode ?? 'ask')
  // The folder of the project that the list shows, unless something says which folder it is.
  const { filter: project } = useProjectFilter(projectNames(snapshot?.projects))
  const here = (snapshot?.projects ?? []).filter((one) => (one.server ?? '') === server)
  const projectFolder = here.find((one) => one.name === project)?.folder
  // With "No project" shown, only a folder that is in none.
  const isOfProject = (path: string) => here.some(({ folder, folders = [] }) => [folder, ...folders].some((one) => path === one || path.startsWith(`${one}/`)))
  const offered = project === NO_PROJECT ? choices?.filter((choice) => !choice.project && !isOfProject(choice.path)) : choices
  // A ticket's session starts in a folder of its project, so no others are offered. An older server says of no folder which
  // project it is of, and then all stay.
  const listed = start && choices?.some((choice) => choice.project) ? choices.filter((choice) => choice.project === start.board.project) : choices
  // A ticket's session opens in its project's folder, or in one that the user says.
  // Not one that is gone or does not answer. Where the choices cannot be read, or not soon, nothing says so. One that was
  // offered because they were late stays, or it would change under the hand that launches.
  const late = useLate(`${server} ${projectFolder}`, choices === null && Boolean(projectFolder))
  const answering = offered?.filter((one) => !one.unanswered)
  const usable = projectFolder && (late || choices?.length === 0 || answering?.some((one) => one.path === projectFolder))
  const preselected = (usable ? projectFolder : offered && (answering?.[0]?.path ?? (server ? '' : healthz?.default_cwd))) || ''
  const folder = ownFolder ?? shell?.cwd ?? (start ? (filled.answer?.cwd ?? '') : preselected)
  /** The folder to preselect is still being read. */
  const waitingForFolder = !start && choices === null && !preselected && ownFolder === null && !shell?.cwd
  const name = ownName ?? filled.answer?.label ?? ''
  const prompt = edited?.text ?? filled.answer?.prompt ?? ''
  /** The answer whose text is shown: an edited one keeps its own, however late another comes. */
  const shown = edited ? edited.from : filled.answer
  /** The prompt that would be sent is still another agent's, or none yet. */
  const waitingForPrompt = Boolean(start) && edited === null && !filled.isFor(agent?.name)

  // A ticket's session and a shell of a place have their group already.
  const hasGroup = !start && !shell
  const groups = groupChoices(snapshot, server)
  // A group that has gone meanwhile is not chosen any more.
  const chosenGroup = ownGroup.key === NEW_GROUP || groups.some(({ key }) => key === ownGroup.key) ? ownGroup : AUTOMATIC
  const join = hasGroup ? joinOf(chosenGroup) : ''

  // A folder can also come from the picker, which is no input of the form.
  const pickFolder = (next: string) => {
    clearError()
    setOwnFolder(next)
  }
  const chooseAgent = (next: string) => {
    setOwnAgent(next)
    setOwnModel(null)
    // An edited prompt stays; another one is read only for an untouched one.
    if (edited === null) filled.ask(next)
  }
  // Agents and folders are of one server. What was typed for the agent goes along.
  const chooseServer = (next: string) => {
    clearError()
    setServer(next)
    setOwnAgent(null)
    setOwnModel(null)
    setOwnMode(null)
    setOwnFolder(null)
    setOwnGroup(AUTOMATIC)
  }
  const useActionText = () => {
    setEdited(null)
    filled.ask(agent?.name)
  }

  const machine = servers.find(({ key }) => key === server)?.name ?? 'this machine'

  /** The session runs already, so a ticket that stays where it is stops nothing. */
  const moveTicket = ({ board, ticket: { key } }: TicketStart) =>
    startedTask(board, key).then(
      ({ moved, status, unsure, why }) => {
        if (moved) toast({ title: `${key} is now ${status}` })
        else if (why) toast({ title: unsure ? `${key} may not have been moved` : `${key} was not moved`, description: why, variant: 'warning' })
      },
      (failure: unknown) => toast({ title: `${key} may not have been moved`, description: errorMessage(failure), variant: 'warning' }),
    )

  const launch = () =>
    run(async () => {
      try {
        const place = { cwd: folder.trim() || undefined, label: name.trim() || undefined, ...(join && { join }) }
        const sent = launchSession(
          asShell
            ? { shell: true, ticket_key: shell?.ticket_key, group: shell?.group, ...place }
            : {
                by_user: true,
                agent: agent?.name ?? '',
                model: model || undefined,
                effort: effort || undefined,
                permission_mode: mode,
                ...place,
                // An action's prompt goes exactly as the user saw it.
                prompt: (start ? prompt : prompt.trim()) || undefined,
                ...(start && { ticket_key: start.ticket.key, ticket_project: start.board.project, ticket_board: start.board.id, origin: start.board.origin, action: start.action.name }),
              },
          server,
        )
        const { session } = await (start ? watched(start.board.project, sent) : sent)
        if (start) void moveTicket(start)
        onClose()
        // The user wants to work in that session, so go straight to it. No note: it would cover the
        // head of the page, and the command to attach is behind Attach there.
        void navigate({ to: '/sessions/$sessionId', params: { sessionId: session.id } })
      } catch (failure) {
        if (failure instanceof APIError && failure.body.session_id) setLeftBehind(failure.body.session_id)
        throw groupError(failure, machine)
      }
    })

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent
        // What gets the focus does not end up behind the buttons.
        className="scroll-pb-28"
        onOpenAutoFocus={(event) => {
          if (!start) return
          event.preventDefault()
          promptRef.current?.focus()
        }}
        onCloseAutoFocus={(event) => {
          if (!returnFocus) return
          event.preventDefault()
          passFocus(returnFocus)
        }}
      >
        <DialogHeader>
          <DialogTitle>{start ? `${start.action.label}: ${start.ticket.key}` : 'New session'}</DialogTitle>
          <DialogDescription>
            {start ? `Start "${start.action.label}" for ticket ${start.ticket.key}.` : asShell ? `Open a shell in a folder of ${machine}, without an agent.` : `Start an agent in a folder of ${machine}.`}
          </DialogDescription>
        </DialogHeader>
        {start && <RunningNote ticket={start.ticket} onFollow={onClose} />}
        <form
          className="space-y-3"
          onChange={clearError}
          onSubmit={(event) => {
            event.preventDefault()
            void launch()
          }}
        >
          {!start && <KindSwitch shell={asShell} onShell={setAsShell} />}
          {!start && !shell && !asShell && (
            <button
              type="button"
              className="min-tap-44 inline-flex items-center gap-1.5 text-sm text-muted-foreground underline-offset-2 hover:text-foreground hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              onClick={() => {
                onClose()
                openResume()
              }}
            >
              <RotateCcw aria-hidden="true" className="h-4 w-4" />
              Resume a past conversation instead
            </button>
          )}
          {/* A ticket is of this server, and a place of its own one. */}
          {servers.length > 0 && !start && !shell && (
            <Field label="Server">{(id) => <ServerSelect id={id} className={fieldClass} value={server} disabled={pending} onChoose={chooseServer} />}</Field>
          )}
          {!asShell && (
            <>
              <Field label="Agent">
                {(id) => (
                  <select id={id} className={fieldClass} value={agent?.name ?? ''} onChange={(e) => chooseAgent(e.target.value)}>
                    {items.map((a) => (
                      <option key={a.name} value={a.name}>
                        {a.name}
                      </option>
                    ))}
                    {agents?.unavailable?.map((a) => (
                      <option key={a.name} value={a.name} disabled>
                        {a.name} (unavailable)
                      </option>
                    ))}
                  </select>
                )}
              </Field>
              {agents?.default_missing && agent && (
                <p role="alert" className="text-xs text-warning-foreground">
                  The default agent is {agents.default_missing}, which cannot be used now. {agent.name} is chosen instead.
                </p>
              )}
              {agents?.unavailable && (
                <ul className="space-y-0.5 break-words text-xs text-muted-foreground">
                  {agents.unavailable.map((a) => (
                    <li key={a.name}>
                      {a.name}: {a.reason}
                    </li>
                  ))}
                </ul>
              )}
              <Field label="Model">
                {(id) => <AgentModelSelect id={id} className={fieldClass} agent={agent} server={server} value={{ model, effort }} onSet={(next) => setOwnModel({ agent: agent?.name, ...next })} />}
              </Field>
              <Field label="Permission mode">
                {(id) => (
                  <select id={id} className={fieldClass} value={mode} onChange={(e) => setOwnMode(e.target.value as PermissionMode)}>
                    {modesOf(agent?.harness).map((m) => (
                      <option key={m} value={m}>
                        {modeWords(agent?.harness, m).name}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
              <p role={mode === 'yolo' ? 'alert' : undefined} className={cn('text-xs', mode === 'yolo' ? 'text-warning-foreground' : 'text-muted-foreground')}>
                {modeWords(agent?.harness, mode).about}
              </p>
            </>
          )}
          <Field label="Folder">
            {(id) => <FolderField id={id} className={fieldClass} required={Boolean(start)} value={folder} choices={listed} server={server} project={start ? start.board.project : project === NO_PROJECT ? null : project} showProject onPick={pickFolder} />}
          </Field>
          <Field label="Name">
            {(id) => <input id={id} className={fieldClass} value={name} onChange={(e) => setName(e.target.value)} placeholder="optional" />}
          </Field>
          {hasGroup && <GroupField className={fieldClass} groups={groups} value={chosenGroup} disabled={pending} onChange={setOwnGroup} />}
          {!asShell && (
            <Field label="Prompt">
              {(id) => (
                <textarea
                  id={id}
                  ref={promptRef}
                  className={fieldClass}
                  rows={start ? 5 : 3}
                  value={prompt}
                  onChange={(e) => setEdited({ text: e.target.value, from: shown })}
                  placeholder={start ? '' : 'optional'}
                />
              )}
            </Field>
          )}
          {start && filled.answer && (
            <PromptNotes answer={shown} offerAction={edited !== null && shown?.agent !== agent?.name} onUseAction={useActionText} />
          )}
          <DialogError title="The action's prompt could not be read" error={filled.error} />
          {!asShell && <DialogError title="The agents could not be loaded" error={loadError} />}
          {!asShell && agents && items.length === 0 && (
            <p role="alert" className="text-sm text-muted-foreground">
              {agents.unavailable ? 'No configured agent can be used. Fix one in Settings, or open a shell.' : `No agent is found on ${machine}. Install Claude Code or Codex, or open a shell.`}
            </p>
          )}
          {/* Always in sight, however long the form is. */}
          <div data-launch-bar className="sticky -bottom-[max(env(safe-area-inset-bottom,0px),2rem)] -mx-6 -mb-[max(env(safe-area-inset-bottom,0px),2rem)] space-y-3 bg-card px-6 pb-[max(env(safe-area-inset-bottom,0px),1rem)] pt-3 md:-bottom-7 md:-mx-7 md:-mb-7 md:px-7 md:pb-5">
            <DialogError title="Launch failed" error={error} />
            {leftBehind && (
              <Link
                to="/sessions/$sessionId"
                params={{ sessionId: leftBehind }}
                onClick={onClose}
                className="inline-flex min-tap-44 items-center text-sm underline underline-offset-2"
              >
                Look at that session
              </Link>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" className="min-tap-44" onClick={onClose} disabled={pending}>
                Cancel
              </Button>
              <Button type="submit" className="min-tap-44" disabled={pending || (!asShell && !agent) || Boolean(leftBehind) || waitingForPrompt || waitingForFolder || join === null}>
                {asShell ? (pending ? 'Opening…' : 'Open shell') : pending ? 'Launching…' : 'Launch'}
              </Button>
            </DialogFooter>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
