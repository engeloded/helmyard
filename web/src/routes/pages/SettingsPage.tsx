import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useBlocker, useLocation, useNavigate, useRouter } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { AgentPlanDialog } from '@/components/agents/AgentPlanDialog'
import { OwnSettings } from '@/components/agents/OwnSettings'
import { RemoteSettings } from '@/components/remote/RemoteSettings'
import { DevicesPanel } from '@/components/settings/DevicesPanel'
import { SaveBar } from '@/components/settings/SaveBar'
import { SettingsForm } from '@/components/settings/SettingsForm'
import { PushPanel } from '@/components/PushPanel'
import { KeyboardSettings } from '@/components/settings/keys/KeyboardSettings'
import { AlertKindsCard } from '@/components/settings/AlertKindsCard'
import { CommandWarning, ConflictNote, LeaveDialog, PowerDialog, ProblemList, RestartNote, WithheldNote } from '@/components/settings/SettingsNotes'
import { SettingsNav, type Mark } from '@/components/settings/SettingsNav'
import { YamlEditor } from '@/components/settings/YamlEditor'
import { EditorPanel } from '@/components/editor/EditorPanel'
import { BrowserRuntimeCard } from '@/components/browser/BrowserRuntimeCard'
import { GitHubPanel } from '@/components/pulls/GitHubPanel'
import { UpdatePanel } from '@/components/settings/UpdatePanel'
import { ENGINE_CARD } from '@/components/setup/EngineSetup'
import { TasksPanel } from '@/components/setup/TasksPanel'
import { HooksPanel } from '@/components/setup/HooksPanel'
import { ServersPanel } from '@/components/servers/ServersPanel'
import { NtfySettings } from '@/components/setup/Ntfy'
import { Button } from '@/components/ui/button'
import { useAgentConfig } from '@/hooks/useAgentConfig'
import { useAgentHooks } from '@/hooks/useAgentHooks'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useSaveAll } from '@/hooks/useSaveAll'
import { useSettings } from '@/hooks/useSettings'
import { useTasksSetup } from '@/hooks/useTasksSetup'
import { useUnavailableAgents } from '@/hooks/useUnavailableAgents'
import { readConfig, setValue, valueAt } from '@/lib/config/configText'
import { planOf } from '@/lib/config/formPlan'
import { changedSections, placeOf } from '@/lib/config/places'
import { anyHasBoards, anyHasJira, rootOf } from '@/lib/config/roots'
import { HOOK_FOLDERS_CARD, isSettingsPath, OWN_SETTINGS, agentOf, sectionAt, SECTIONS, titleOf, type SectionId } from '@/lib/config/sections'
import { errorMessage } from '@/lib/errorMessage'
import { setPalette } from '@/lib/palette'
import { cn } from '@/lib/utils'
import { useUnsaved } from '@/lib/workspace/edits'
import { useShell } from '../shellContext'
import { Alert } from '@/components/ui/alert'

const TICKETS_FROM = 'projects.*.tasks.mode'

/** These can say what runs on this machine. */
const WITH_COMMANDS: SectionId[] = ['agents', 'projects', 'file']

const placeFor = (path: string): HTMLElement | null => {
  for (let words = path.split('.'); words.length > 0; words = words.slice(0, -1)) {
    const place = document.getElementById(words.join('.'))
    if (place) return place
  }
  return null
}

/** Goes to what the address names inside a section, or to the nearest thing around it. For a setting
 *  that is hidden, it is the choice that decides. */
function showPlace(hash: string) {
  const place = placeFor(hash) ?? placeFor(rootOf(hash) ?? '')
  place?.scrollIntoView?.({ block: 'start' })
}

/** The settings, a section at a time. The forms and the config file change the same text, and only
 *  the text is saved. All sections stay in place while one shows, so that nothing typed is lost. */
export function SettingsPage() {
  const { toast, healthz } = useShell()
  const navigate = useNavigate()
  const router = useRouter()
  const { pathname, hash, state, search } = useLocation()
  const chosen = agentOf(search)
  // The way that the setup chose. It is taken out of the history at once, so that no reload and no way back asks
  // Tailscale or Cloudflare again.
  const [way, setWay] = useState(state.remoteWay)
  const useUpWay = useCallback(() => setWay(undefined), [])
  useEffect(() => {
    const at = router.history.location
    if (at.state.remoteWay) router.history.replace(at.href, { ...at.state, remoteWay: undefined })
  }, [router])
  // Without a section, a phone shows the list of them and a wide screen the first one.
  const named = sectionAt(pathname)
  const section = named ?? 'general'
  const settings = useSettings((now) => {
    // The shell hears of it only at its next look at the daemon.
    setPalette(now.settings?.theme?.palette)
    toast({ title: 'The new settings are in force' })
  })
  const { file, text, change, check, failure, theirs, restart } = settings
  const agents = useAgentConfig(section === 'agents', () => toast({ title: 'Agent settings saved', description: 'Running sessions may need a restart to take them up.' }))
  const hooks = useAgentHooks()
  const engine = useTasksSetup(section === 'projects', `${file?.revision} ${file?.started_at}`)
  const { recheck } = settings
  useEffect(() => {
    if (engine.isUsable) recheck()
  }, [engine.isUsable, recheck])
  const unavailable = useUnavailableAgents(file?.revision)
  const hasConfig = settings.dirty && !file?.withheld
  const saveAll = useSaveAll({
    settings, agents, hasConfig,
    onSaved: () => toast({ title: 'Settings saved' }),
    onAgentsFailed: () => {
      // Whoever left meanwhile is not called back.
      if (isSettingsPath(router.state.location.pathname)) void navigate({ to: '/settings/$section', params: { section: 'agents' }, search: { agent: chosen }, hash: OWN_SETTINGS })
    },
  })
  const [goTo, setGoTo] = useState<{ line: number }>()
  // A form begins anew after Discard, without what was only half chosen in it.
  const [discards, setDiscards] = useState(0)
  const [editError, setEditError] = useState<string | null>(null)
  usePageTitle(named ? `${titleOf(named)} · Settings` : 'Settings')

  const root = useMemo(() => readConfig(text), [text])
  const savedRoot = useMemo(() => readConfig(file?.text ?? ''), [file?.text])
  const cards = useMemo(() => planOf(file?.fields ?? []), [file?.fields])

  // Of the tickets, only Jira's token can be a command. Its settings are offered only where the feature is on.
  const hasJira = !!file?.fields.some((field) => field.path === 'projects.*.tasks.mode') && anyHasJira(valueAt(root, ['projects']))
  const isDirty = settings.dirty || agents.dirty
  const leaving = useBlocker({
    shouldBlockFn: ({ next }) => isDirty && !isSettingsPath(next.pathname) && next.pathname !== '/login',
    enableBeforeUnload: () => isDirty,
    withResolver: true,
  })

  useUnsaved(isDirty, '/settings')

  // A new section starts at its top. What had the focus on a phone is gone with the list.
  const heading = useRef<HTMLHeadingElement>(null)
  const shown = useRef(named)
  useEffect(() => {
    if (section !== 'file') setGoTo(undefined)
    if (shown.current === named) return
    shown.current = named
    document.getElementById('main-content')?.scrollTo?.(0, 0)
    if (named && (document.activeElement === document.body || !document.activeElement?.checkVisibility?.())) heading.current?.focus({ preventScroll: true })
  }, [named, section])
  // A place in the form is there only once the file is read.
  const isRead = file !== null
  useEffect(() => {
    if (hash) showPlace(hash)
  }, [hash, section, isRead, state.__TSR_key])

  const openText = (line?: number) => {
    setGoTo(line ? { line } : undefined)
    void navigate({ to: '/settings/$section', params: { section: 'file' } })
  }
  const write = (next: string) => {
    setEditError(null)
    change(next)
  }
  const edit = (make: (text: string) => string) => {
    try {
      write(make(text))
    } catch (error) {
      setEditError(errorMessage(error))
    }
  }
  /** The address of this page has to stay among the allowed ones. */
  const allowThisPage = () =>
    edit((now) => {
      const origins = valueAt(readConfig(now), ['allowed_origins'])
      return setValue(now, ['allowed_origins'], [...(Array.isArray(origins) ? origins : []), window.location.origin])
    })
  const discard = () => {
    if (file && hasConfig) write(file.text)
    agents.discard()
    setDiscards((count) => count + 1)
  }

  const problems = failure?.problems ?? check?.problems ?? []
  const busy = settings.saving || saveAll.held || restart === 'waiting'
  const inConfig = useMemo(() => (hasConfig && file ? changedSections(savedRoot, root, file.fields) : new Set<SectionId>()), [hasConfig, file, savedRoot, root])
  const changed = SECTIONS.map(({ id }) => id).filter((id) => inConfig.has(id) || (id === 'agents' && agents.dirty))
  const wrong = new Set(problems.map((problem) => placeOf(problem.path, file?.fields ?? [])))
  if (agents.failure) wrong.add('agents')
  const hasHooks = hooks.items?.some((item) => item.state !== 'missing' && item.state !== 'broken') ?? false
  const hasHooksToDo = hooks.items?.some((item) => item.state !== 'ok') ?? false
  const markOf = (id: SectionId): Mark | undefined => (wrong.has(id) ? 'error' : changed.includes(id) ? 'edited' : id === 'agents' && hasHooksToDo ? 'todo' : undefined)
  const marks = Object.fromEntries(SECTIONS.map(({ id }) => [id, markOf(id)])) as Partial<Record<SectionId, Mark>>

  const formOf = (sectionCards: (typeof cards)[SectionId]) => {
    if (!file || file.withheld || sectionCards.length === 0) return null
    if (!root) {
      return (
        <p className="py-10 text-center text-sm text-muted-foreground">
          The form cannot read the file as it stands. Correct it under{' '}
          <Link to="/settings/$section" params={{ section: 'file' }} className="text-foreground underline underline-offset-2">
            Config file
          </Link>
          .
        </p>
      )
    }
    return (
      <fieldset key={discards} disabled={busy} className="min-w-0">
        <SettingsForm fields={file.fields} cards={sectionCards} root={root} saved={savedRoot} problems={problems} hasHooks={hasHooks} unavailable={unavailable} notReady={engine.why ? { field: TICKETS_FROM, choice: 'builtin', why: engine.why, card: ENGINE_CARD } : undefined} edit={edit} openText={openText} extras={{ ntfy: <NtfySettings text={text} root={root} remote={file.remote_origin} edit={edit} /> }} />
      </fieldset>
    )
  }

  return (
    <div className="mx-auto max-w-6xl space-y-4 md:space-y-5">
      <h1 className={cn('text-[1.75rem] font-display font-normal leading-[1.08] tracking-[-0.02em] md:pt-2 md:text-[2.625rem]', named && 'max-md:sr-only')}>Settings</h1>
      <div className="grid grid-cols-[minmax(0,1fr)] md:grid-cols-[14.5rem_minmax(0,1fr)] md:gap-6">
        <SettingsNav section={section} marks={marks} className={named && 'max-md:hidden'} />
        <div className={cn('min-w-0 space-y-4', !named && 'max-md:order-first')}>
          {/* The problems go with the bar that refuses to save them, so that it never covers them. */}
          <div className={cn('z-20 space-y-2 empty:hidden', isDirty && 'sticky top-0')}>
            {isDirty && (hasConfig || agents.dirty) && (
              <SaveBar
                changed={changed}
                hasConfig={hasConfig}
                // Where the daemon cannot restart itself, the file can only be saved.
                canApply={!file?.restart.how}
                disabled={busy || agents.busy || (hasConfig && (theirs !== null || problems.length > 0))}
                busy={busy}
                saving={settings.saving}
                onDiscard={discard}
                onSave={(apply) => void saveAll.start(apply)}
              />
            )}
            {file && !file.withheld && problems.length > 0 && <ProblemList problems={problems} fields={file.fields} onLine={openText} />}
          </div>
          {!file && !failure && <p className="py-10 text-center text-sm text-muted-foreground">Loading the settings…</p>}
          {file && !isDirty && <RestartNote file={file} restart={restart} onApply={() => void settings.apply()} />}
          {theirs && <ConflictNote theirs={theirs} onTheirs={settings.useTheirs} onMine={settings.keepMine} />}
          {(failure || editError) && !failure?.problems && (
            <Alert className="space-y-2">
              <p>{failure ? failure.message : editError}</p>
              {failure?.reason === 'origin_not_allowed' && (
                <Button variant="outline" size="sm" className="text-foreground" onClick={allowThisPage}>
                  Allow {window.location.origin}
                </Button>
              )}
              {!file && (
                <Button variant="outline" size="sm" className="text-foreground" onClick={settings.load}>
                  Try again
                </Button>
              )}
            </Alert>
          )}
          {file?.withheld && <WithheldNote file={file} mine={text} onReload={settings.reload} />}
          {!file?.withheld &&
            check?.warnings.map((warning) => (
              <p key={warning} className="break-words px-1.5 text-sm text-muted-foreground">
                Note: {warning}
              </p>
            ))}

          <div className={cn('space-y-4', !named && 'max-md:hidden')}>
            <Link to="/settings" className="-ml-1 inline-flex min-h-11 items-center gap-1 rounded-full pr-3 text-sm font-medium text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:hidden">
              <ChevronLeft aria-hidden="true" className="h-4 w-4" />
              All settings
            </Link>
            {SECTIONS.map(({ id, title, about }) => (
              <div key={id} hidden={id !== section} data-section={id} className="space-y-6">
                <div className="px-1.5">
                  <h2 ref={id === section ? heading : undefined} tabIndex={-1} className="text-2xl font-semibold tracking-[-0.025em] outline-none">
                    {title}
                  </h2>
                  <p className="text-sm text-muted-foreground">{about}</p>
                </div>
                {WITH_COMMANDS.includes(id) && (id !== 'projects' || hasJira) && <CommandWarning />}
                {id === 'keyboard' && id === section && <KeyboardSettings />}
                {id === 'servers' && <ServersPanel />}
                {id === 'notifications' && <AlertKindsCard active={id === section} channels={healthz?.alerts} github={healthz?.github} />}
                {formOf(id === 'agents' ? cards.agents.filter(({ title }) => title !== HOOK_FOLDERS_CARD) : cards[id])}
                {id === 'projects' && healthz?.tasks === 'on' && anyHasBoards(valueAt(savedRoot, ['projects'])) && (
                  <p className="px-1.5 text-sm text-muted-foreground">
                    Each board has settings of its own:{' '}
                    <Link to="/tasks/settings" className="min-tap-44 text-foreground underline underline-offset-2">
                      Board settings
                    </Link>
                  </p>
                )}
                {id === 'projects' && id === section && <TasksPanel engine={engine} canChoose={file?.fields.some(({ path, choices }) => path === TICKETS_FROM && choices?.includes('builtin')) ?? false} />}
                {id === 'notifications' && id === section && <PushPanel look={`${file?.revision}|${file?.started_at}|${healthz?.alerts?.push}`} className="rounded-2xl border border-border px-4 py-3" />}
                {id === 'remote' && id === section && (
                  <>
                    <RemoteSettings way={way} onWayUsed={useUpWay} unsaved={isDirty} startedAt={file?.started_at} allowed={file?.settings?.allowed_origins} toast={toast} onRestarted={settings.refresh} />
                    <DevicesPanel toast={toast} />
                  </>
                )}
                {id === 'general' && <UpdatePanel />}
                {id === 'general' && <EditorPanel />}
                {id === 'general' && <BrowserRuntimeCard />}
                {id === 'general' && id === section && <GitHubPanel />}
                {id === 'agents' && (
                  <OwnSettings
                    key={`own ${discards}`}
                    agents={agents}
                    disabled={busy || agents.busy}
                    chosen={chosen}
                    onChoose={(agent) => void navigate({ to: '/settings/$section', params: { section: 'agents' }, search: agent ? { agent } : {}, replace: true })}
                  />
                )}
                {id === 'agents' && (
                  <>
                    <HooksPanel hooks={hooks} />
                    {root && formOf(cards.agents.filter(({ title }) => title === HOOK_FOLDERS_CARD))}
                  </>
                )}
                {id === 'file' && id === section && file && !file.withheld && (
                  <fieldset disabled={busy} className="min-w-0 space-y-2">
                    <p className="break-words px-1.5 text-xs text-muted-foreground">
                      <code className="break-all font-mono">{file.path}</code>
                      {file.exists ? '' : ', which does not exist yet: the defaults hold'}. Comments stay as you write them, and the last 10 versions are kept beside it.
                    </p>
                    <YamlEditor text={text} problems={problems} goTo={goTo} onChange={write} />
                  </fieldset>
                )}
              </div>
            ))}
          </div>
        </div>
      </div>

      {saveAll.powers && (
        <PowerDialog
          powers={saveAll.powers}
          saveLabel={agents.dirty ? 'Continue' : saveAll.apply ? 'Save and apply' : 'Save'}
          saving={settings.saving || saveAll.held}
          onSave={() => void saveAll.acceptPowers()}
          onClose={saveAll.refusePowers}
        />
      )}
      {agents.plan && <AgentPlanDialog plan={agents.plan} saving={agents.busy || saveAll.held} onSave={() => void saveAll.acceptPlan()} onClose={agents.closePlan} />}
      {leaving.status === 'blocked' && <LeaveDialog onLeave={leaving.proceed} onStay={leaving.reset} />}
    </div>
  )
}
