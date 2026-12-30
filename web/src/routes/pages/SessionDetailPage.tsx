import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { AlertCircle, Ellipsis, FileDiff, PanelRight, X } from 'lucide-react'
import { Badge, type BadgeProps } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/components/ui/sheet'
import { WebTerminal } from '@/components/advanced/WebTerminal'
import { ChatBoundary } from '@/components/chat/ChatBoundary'
import { ChatView } from '@/components/chat/ChatView'
import { ChatTextSize } from '@/components/chat/ChatTextSize'
import { SessionViewSwitch } from '@/components/chat/SessionViewSwitch'
import { setupLine, setupParts } from '@/components/chat/chatSetup'
import { useSessionView, type SessionView } from '@/components/chat/sessionView'
import { RestartSessionDialog } from '@/components/RestartSessionDialog'
import { ResumeDialog } from '@/components/ResumeDialog'
import { EndSessionDialog } from '@/components/EndSessionDialog'
import { DeleteDialog } from '@/components/DeleteDialog'
import { AttachDialog } from '@/components/AttachDialog'
import { EditableSessionLabel } from '@/components/EditableSessionLabel'
import { NoTerminalState, noTerminalReason } from '@/components/NoTerminalState'
import { OpenShell } from '@/components/OpenShell'
import { SessionActions, hasLiveTerminal } from '@/components/SessionActions'
import { NewWindowButton } from '@/components/NewWindowButton'
import { editorElsewhere, editorPagePath, editorTarget } from '@/lib/editor'
import { useEditorFolder } from '@/hooks/useEditorFolder'
import { EditorFolderMenu } from '@/components/session/EditorFolderMenu'
import { QuotaUsed } from '@/components/QuotaUsed'
import { StateDot } from '@/components/StateDot'
import { SessionBadge } from '@/components/SessionBadge'
import { WaitingMail, useWaitingMail } from '@/components/WaitingMail'
import { SessionMetadata } from '@/components/SessionMetadata'
import { ChangesCount } from '@/components/session/Changes'
import { SessionSide } from '@/components/session/SessionSide'
import { checkTerminal, getSession, getTerminalText, terminalUrl, sendTerminalPhoto, terminalSubprotocol } from '@/api/client'
import type { AgentSetup, Session } from '@/api/types'
import { ToList } from '@/components/simple/ToList'
import { useSidebarLayout } from '@/lib/view'
import { BackButton } from '../BackButton'
import { navItems } from '../Nav'
import { LOOKS, viewOf, waitFor, type SessionView as StateView } from '@/lib/sessionState'
import { PaneControls } from '@/components/workspace/PaneControls'
import { SplitMenu } from '@/components/workspace/SplitMenu'
import { askCommand, showsView } from '@/lib/workspace/ask'
import { IN_PANE } from '@/lib/workspace/pane'
import { useShell } from '../shellContext'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useSidePanel } from '@/hooks/useSidePanel'
import { useLeaveEnded } from '@/hooks/useToList'
import { useTerminalGeneration, useTerminalReturn } from '@/hooks/useTerminalReturn'
import { cn } from '@/lib/utils'
import { liveRowOf } from '@/lib/derivedRows'
import { agentEndWords } from '@/lib/agentEnd'
import { errorMessage } from '@/lib/errorMessage'
import { isShell } from '@/lib/sessionKind'
import { useWideScreen } from '@/lib/useWideScreen'
import { ServersAwayOver } from '@/components/ServersAway'
import { ServerLabel, serverTrouble } from '@/components/ServerLabel'
import { tellBack } from '@/lib/networkBack'
import { serverOf } from '@/lib/serverRef'
import { sessionLabel } from '@/lib/sessionName'
import { shownAs } from '@/lib/permissionModes'
import { Tip } from '@/components/ui/tip'

// One session: its name, state, actions and details, and one of two views of it. The terminal is
// connected only while it is shown. Chat is the conversation, read from the agent's transcript; a
// session without one stays with the terminal.
const TERMINAL_SUBPROTOCOLS = [terminalSubprotocol]

/** What of a session makes its page read the row again when it changes. */
const lifeOf = (row: Pick<Session, 'state' | 'agent_exited' | 'exit_code' | 'label' | 'restart_run_id'>) =>
  `${row.state} ${row.agent_exited} ${row.exit_code} ${row.label ?? ''} ${row.restart_run_id ?? ''}`

const STATE_BADGES: Partial<Record<StateView, BadgeProps['variant']>> = { needs_you: 'warning', finished: 'news', running: 'success', idle: 'muted', open: 'muted', ended: 'muted' }

export function SessionDetailPage() {
  // Typed by the router registration's params.parse: { sessionId: string }.
  const { sessionId } = useParams({ from: '/sessions/$sessionId' })
  const navigate = useNavigate()
  const { snapshot, toast, aroundTerminal, healthz, servers } = useShell()
  const serverKey = serverOf(sessionId)
  const server = servers?.find((s) => s.key === serverKey)
  // How the session stands is not known then.
  const isAway = server !== undefined && server.state !== 'online'
  // The editor here has only the folders of this machine.
  const hasEditor = healthz?.editor?.installed && !serverKey

  const [session, setSession] = useState<Session | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  // settledForId records which sessionId the currently-held session/error
  // state belongs to. It is set in BOTH the success and failure branches of
  // the metadata fetch below (never inferred from `session`'s nullness alone
  // — a failed fetch also leaves `session` null, which would otherwise be
  // indistinguishable from "this session is genuinely absent"), so the
  // `navigating` derivation below stays symmetric for every predecessor
  // outcome, not just a successful one.
  const [settledForId, setSettledForId] = useState<string | null>(null)
  // refreshKey refetches the metadata after a lifecycle action changes the row.
  const [refreshKey, setRefreshKey] = useState(0)
  // sessionFetchGeneration/sessionLandedGeneration back EditableSessionLabel's
  // optimistic-override reconciliation (not `session.label`'s VALUE — see the
  // `overrideGeneration` comment there for why a value comparison is
  // insufficient). Both are keyed by REQUEST START ORDER, assigned by
  // nextFetchIdRef below, not by landing order: a fetch that started EARLIER
  // but happens to land LATER (e.g. a slow refetch still in flight when a
  // save resolves) must still count as stale, so staleness has to be judged
  // by when a read was ISSUED, not when it happens to arrive.
  //   - sessionFetchGeneration: the id of the most recently STARTED fetch.
  //   - sessionLandedGeneration: the id of the fetch whose result currently
  //     populates `session` (only ever advances forward — the ignore-guard
  //     below ensures at most one non-cancelled fetch can be in flight at a
  //     time, so out-of-order network arrival of an already-cancelled older
  //     fetch can never regress it).
  const nextFetchIdRef = useRef(0)
  const [sessionFetchGeneration, setSessionFetchGeneration] = useState(0)
  const [sessionLandedGeneration, setSessionLandedGeneration] = useState(0)

  const [resumeOpen, setResumeOpen] = useState(false)
  const [endForId, setEndForId] = useState<string | null>(null)
  const endOpen = endForId === sessionId
  const setEndOpen = (open: boolean) => setEndForId(open ? sessionId : null)
  // Back over several pages can leave a question open, which must not wait for a return.
  useEffect(() => setEndForId(null), [sessionId])
  const [restart, setRestart] = useState<{ session: Session; returnFocus: HTMLElement | null } | null>(null)
  useEffect(() => setRestart(null), [sessionId])
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [attachOpen, setAttachOpen] = useState(false)

  // Metadata fetch — locate the row by id via the paged list. fetchId is
  // assigned HERE, synchronously, before the async call — it is this
  // request's fixed identity for the rest of its lifetime, independent of
  // when (or whether, given `ignore`) it actually lands.
  useEffect(() => {
    let ignore = false
    const held = session?.id === sessionId
    const fetchId = ++nextFetchIdRef.current
    setSessionFetchGeneration(fetchId)
    setLoading(true)
    getSession(sessionId)
      .then((s) => {
        if (!ignore) {
          setSession(s)
          setError(null)
          setSettledForId(sessionId)
          setSessionLandedGeneration(fetchId)
        }
      })
      .catch((e) => {
        if (!ignore) {
          setError(errorMessage(e))
          setSettledForId(sessionId)
          // A failed re-read says nothing about the row on screen, so that one stays.
          if (!held) {
            setSession(null)
            setSessionLandedGeneration(fetchId)
          }
        }
      })
      .finally(() => {
        if (!ignore) setLoading(false)
      })
    return () => {
      ignore = true
    }
    // `session` only tells which row was held when this read began.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sessionId, refreshKey])

  // currentSession gates ALL rendering below to the row matching the ROUTE's
  // sessionId param. TanStack Router reuses this route component instance
  // across a same-page session-to-session navigation, and the metadata fetch
  // above is async — so between the URL changing to a new sessionId and its
  // fetch resolving, `session` state can still hold the PREVIOUS session's
  // row. A render-time derived filter (rather than clearing `session` in a
  // useEffect, which only commits AFTER paint — still leaving one frame
  // where the prior row, including its now-interactive label editor, is
  // painted and actionable under the new URL) closes that window with zero
  // latency: a mismatched row is simply never rendered, for even one frame.
  const currentSession = session && session.id === sessionId ? session : null
  // navigating is currentSession's stale-state signal for the OTHER
  // direction: between the URL changing and the metadata effect's
  // setLoading(true) landing, the held session/error state still belongs
  // to the PREVIOUS sessionId, which would otherwise flash a stale
  // "Session not found" or a stale error message under the new URL.
  //
  // Keyed on settledForId, not session's nullness: a FAILED fetch also
  // leaves session null (see .catch above), so `session !== null` alone
  // only catches success-then-navigate and misses the symmetric
  // error-then-navigate case. settledForId is set in both .then and
  // .catch, so it reflects the last settled outcome regardless of kind,
  // closing the gap for both banners identically.
  //
  // A genuine not-found still settles settledForId to the current id, so
  // navigating goes false and the honest not-found banner still renders.
  const navigating = settledForId !== sessionId

  const hasLiveTmuxSession = currentSession !== null && hasLiveTerminal(currentSession)

  const terminalGeneration = useTerminalGeneration(sessionId, currentSession?.restart_run_id)

  // It must not depend on the row itself: a new wire reconnects the open terminal.
  const terminalWire = useMemo(() => {
    if (!hasLiveTmuxSession) return null
    return {
      connectUrl: terminalUrl(sessionId),
      subprotocols: TERMINAL_SUBPROTOCOLS,
    }
  }, [sessionId, hasLiveTmuxSession])

  // The row on screen is older than a lifecycle action (Resume, Restart, End session), or than the daemon's answer
  // that the session has no terminal. The terminal itself keeps asking now and then, so it is
  // back when the session is resumed, from wherever.
  const rereadSession = () => {
    setRefreshKey((k) => k + 1)
  }

  // Unlike the other session actions, a successful Delete removes the row entirely — a
  // refetch would just land on the "Session not found" fallback state, so
  // navigate straight back to the list instead of refetching. It takes
  // the place of the deleted session, so that Back does not lead there again.
  const handleDeleteSuccess = () => {
    void navigate({ to: '/', replace: true })
  }

  const leaveEnded = useLeaveEnded()

  const liveRow = liveRowOf(snapshot, sessionId)
  const wait = waitFor(snapshot, sessionId)
  const stands = currentSession ? viewOf({ ...currentSession, activity: liveRow?.activity, paused: liveRow?.paused }, wait, isAway) : undefined
  const mail = useWaitingMail(sessionId, liveRow?.mail, currentSession?.state === 'dead' && !liveRow, snapshot?.updated_at)

  // Read metadata when the live session appears, changes, or leaves the snapshot, and with every
  // snapshot while it is starting or stopping.
  const settling = currentSession?.state === 'pending' || currentSession?.state === 'stopping'
  const liveView = settling ? snapshot?.updated_at : liveRow ? lifeOf(liveRow) : 'absent'
  const readForRef = useRef({ id: '', liveView: '' })
  useEffect(() => {
    if (loading || !liveView) return
    const last = readForRef.current
    if (liveView === 'absent' && (last.id !== sessionId || isAway)) return
    readForRef.current = { id: sessionId, liveView }
    // The first live view can be ahead already: the agent may end between the two.
    const before = last.id === sessionId ? last.liveView : currentSession && !settling ? lifeOf(currentSession) : liveView
    if (before !== liveView) setRefreshKey((k) => k + 1)
    // The row only tells what the first live view is compared with.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loading, liveView, sessionId, isAway])

  // What failed while its server was away is read when that is back.
  const serverState = server?.state
  const lastServerState = useRef(serverState)
  useEffect(() => {
    if (serverState === 'online' && lastServerState.current && lastServerState.current !== 'online') {
      setRefreshKey((k) => k + 1)
      tellBack() // the terminal and the chat can have given up
    }
    lastServerState.current = serverState
  }, [serverState])

  // An ended session is not in the snapshot, so nothing there would tell of a resume.
  useTerminalReturn(sessionId, currentSession?.state === 'dead' && !liveRow, snapshot?.updated_at, rereadSession)

  usePageTitle(currentSession ? sessionLabel(currentSession) : 'Session')

  // On a touch screen the name, the actions and the app's navigation make way for a live terminal.
  // They move to a sheet, which a button among the terminal's keys opens. It belongs to one session,
  // because this component stays mounted when the page changes sessions.
  // So nothing that comes and goes on the page, like a badge, changes the terminal's size: that
  // would take the window from the viewer that is in use.
  const [sheetForId, setSheetForId] = useState<string | null>(null)
  const sheetButtonRef = useRef<HTMLButtonElement>(null)
  const hasChat = currentSession !== null && !isShell(currentSession)
  const asked = useSearch({ strict: false }).view
  const setAsked = useCallback((to?: SessionView) => void navigate({ to: '.', search: to ? { view: to } : {}, state: true, replace: true }), [navigate])
  const { view, choose, openTerminal } = useSessionView({ sessionId, isKnown: currentSession !== null, canChat: hasChat, asked, setAsked })
  useEffect(() => showsView(sessionId, view), [sessionId, view])
  const inChat = view === 'chat'
  // A pane has one line for all of it, whatever it shows.
  const titleHidden = IN_PANE || (aroundTerminal !== 'page' && (terminalWire !== null || inChat))
  const oneLine = titleHidden && (IN_PANE || inChat)
  // Beside the session it is one more column; elsewhere it covers the session.
  const side = useSidePanel(sessionId, aroundTerminal !== 'page')
  /** What Chat last saw the agent run with, which the terminal's title keeps. */
  const [seen, setSeen] = useState<{ id: string; setup: AgentSetup } | null>(null)
  const setSetup = useCallback((setup: AgentSetup | null) => setup && setSeen({ id: sessionId, setup }), [sessionId])
  const setup = seen?.id === sessionId ? seen.setup : null
  // There is room for one panel beside Chat, so what the agent shows covers the other while it is
  // open. That one is still as the user left it afterwards.
  const [shownForId, setShownForId] = useState<string | null>(null)
  const besideOpen = inChat && shownForId === sessionId
  const setBesideOpen = useCallback((open: boolean) => setShownForId(open ? sessionId : null), [sessionId])
  const sideOpen = side.isOpen && !(side.beside && besideOpen)
  const setSideOpen = (open: boolean) => {
    if (open) setBesideOpen(false)
    side.setOpen(open)
  }
  const isWide = useWideScreen()
  const hasSidebar = useSidebarLayout()
  const backButton = IN_PANE ? <BackButton /> : hasSidebar ? null : <ToList from={sessionId} />
  const [changed, setChanged] = useState<{ id: string; files: number } | null>(null)
  const onCount = useCallback((files: number) => setChanged({ id: sessionId, files }), [sessionId])
  const stamp = currentSession ? `${currentSession.state} ${currentSession.updated_at} ${currentSession.agent_exited} ${wait?.key ?? ''}` : ''
  const editor = useEditorFolder(sessionId, stamp, !!(hasEditor && currentSession))
  const found = editor.data?.folder
  const editorFolder = currentSession && editorTarget(currentSession, found)
  const elsewhere = currentSession && editorElsewhere(currentSession.cwd, found)
  const sidePanel = currentSession && (
    <SessionSide
      key={sessionId}
      session={currentSession}
      stamp={`${stamp} ${liveRow?.activity ?? ''}`}
      editor={editor}
      onCount={onCount}
      // Beside a terminal it stays narrow: another width would change the size of the terminal.
      unfolds={inChat && side.beside && isWide}
      onLeave={side.beside ? undefined : () => side.setOpen(false)}
    />
  )
  const sideButton = currentSession && (
    <Tip label="Files and timeline">
      <Button
        size="sm"
        variant={side.beside && sideOpen ? 'secondary' : 'ghost'}
        className="h-9 w-9 shrink-0 p-0"
        aria-label="Files and timeline"
        aria-expanded={sideOpen}
        onClick={() => setSideOpen(!sideOpen)}
      >
        <PanelRight aria-hidden="true" className="h-4 w-4" />
      </Button>
    </Tip>
  )
  const changedFiles = changed?.id === sessionId ? changed.files : 0
  const changesButton = currentSession && inChat && (
    <Tip label="Changes">
      <Button
        size="sm"
        variant="ghost"
        className="relative min-tap-44 h-9 shrink-0 gap-1.5 px-2 max-md:w-9 max-md:p-0"
        aria-label={changedFiles > 0 ? `Changes, ${changedFiles} not committed` : 'Changes'}
        aria-expanded={sideOpen}
        onClick={() => setSideOpen(!sideOpen)}
      >
        <FileDiff aria-hidden="true" className="h-4 w-4" />
        <span className="hidden md:inline">Changes</span>
        {changedFiles > 0 && <span className="text-xs tabular-nums text-muted-foreground max-md:absolute max-md:-top-0.5 max-md:right-0 max-md:text-[11px]">{changedFiles > 999 ? '999+' : changedFiles}</span>}
      </Button>
    </Tip>
  )
  // The switch can be in the sheet. The focus then goes to the button that opened it, in the new view.
  const chooseView = (to: SessionView) => {
    setSheetForId(null)
    choose(to)
  }
  const splitMenu = currentSession && <SplitMenu session={currentSession} view={hasChat ? view : null} editorFolder={found} />
  const viewSwitch = hasChat && <SessionViewSwitch view={view} onView={chooseView} />
  // Not the id, which tells the user nothing while the session is read.
  const title = currentSession ? sessionLabel(currentSession) : 'Session'
  /** Where Chat has seen nothing of it, what the session was started with. */
  const runsWith = currentSession && (setup?.model || setup?.mode ? setup : { model: currentSession.model, effort: currentSession.effort, mode: currentSession.permission_mode && shownAs(currentSession.harness, currentSession.permission_mode) })
  const sheetButton = (look: 'icon' | 'word') => (
    <Tip label={look === 'icon' ? 'Session actions' : undefined}>
      <Button
        ref={sheetButtonRef}
        size="sm"
        variant={look === 'icon' ? 'ghost' : 'outline'}
        className={cn('min-tap-44 shrink-0', look === 'icon' ? 'h-9 w-9 p-0' : 'h-10 text-xs')}
        aria-label="Session actions"
        aria-haspopup="dialog"
        onClick={() => setSheetForId(sessionId)}
      >
        {look === 'icon' ? <Ellipsis className="h-4 w-4" /> : 'Session'}
      </Button>
    </Tip>
  )
  const openDialog = (setOpen: (open: boolean) => void) => {
    setSheetForId(null)
    setOpen(true)
  }
  const closable = currentSession && currentSession.state !== 'dead' && currentSession.state !== 'stopping'
  // The sheet has the action on narrow screens and in panes.
  const endButton = closable && !IN_PANE && inChat && (
    <Tip label="End session">
      <Button size="sm" variant="ghost" className="min-tap-44 h-9 w-9 shrink-0 p-0 text-muted-foreground max-[429px]:hidden" aria-label="End session" onClick={() => openDialog(setEndOpen)}>
        <X aria-hidden="true" className="h-4 w-4" />
      </Button>
    </Tip>
  )
  const heading = (showQuota: boolean) => (
    <h1 className="text-xl font-semibold flex flex-wrap md:text-2xl items-center gap-2 md:gap-3">
      {currentSession ? (
        // key={currentSession.id}: TanStack Router reuses this route
        // component instance across a same-page session-to-session
        // navigation (only the sessionId param changes), so without a key,
        // EditableSessionLabel's internal state (optimisticRawLabel,
        // in-progress edit/draft) would leak from the PREVIOUS session onto
        // the newly-loaded one. Keying on the id forces a clean remount
        // whenever the target session actually changes.
        <EditableSessionLabel
          key={currentSession.id}
          session={currentSession}
          sessionFetchGeneration={sessionFetchGeneration}
          sessionLandedGeneration={sessionLandedGeneration}
          onUpdated={rereadSession}
          toast={toast}
        />
      ) : (
        <span className="truncate">{title}</span>
      )}
      <ServerLabel of={sessionId} />
      {/* The terminal of an agent that ended still runs, which is not what the user asks. */}
      {stands && !isAway && !currentSession?.agent_exited && stands !== 'paused' && (
        <Badge variant={STATE_BADGES[stands] ?? 'secondary'} className="text-xs">
          {LOOKS[stands].label}
        </Badge>
      )}
      {currentSession && isShell(currentSession) && <Badge variant="secondary" className="text-xs">Plain terminal</Badge>}
      {currentSession && !isAway && <SessionBadge view={currentSession.agent_exited ? stands : undefined} agentExited={currentSession.agent_exited} exitCode={currentSession.exit_code} paused={liveRow?.paused} />}
      {currentSession && !isShell(currentSession) && (
        <span data-session-setup className="text-xs font-normal text-muted-foreground">
          {setupLine(runsWith, currentSession.harness, currentSession.agent)}
        </span>
      )}
      {showQuota && <QuotaUsed quota={isAway ? undefined : liveRow?.quota} className="text-xs font-normal text-muted-foreground" />}
    </h1>
  )
  const details = currentSession && (
    <div className="flex flex-wrap items-start gap-x-1">
      <SessionActions
        session={currentSession}
        onResume={() => openDialog(setResumeOpen)}
        onAttach={() => openDialog(setAttachOpen)}
        onEnd={() => openDialog(setEndOpen)}
        onRestart={() => {
          setRestart({ session: currentSession, returnFocus: sheetForId === sessionId ? sheetButtonRef.current : null })
          setSheetForId(null)
        }}
        onDelete={() => openDialog(setDeleteOpen)}
      />
      {hasEditor && editorFolder && (
        <Link
          to="/editor"
          search={editorFolder}
          className={cn(buttonVariants({ variant: 'ghost', size: 'sm' }), 'min-tap-44 h-7 max-w-full px-2 text-xs')}
          title={elsewhere ? `Open ${editorFolder.folder} in VS Code` : "Open this session's folder in VS Code"}
        >
          <span className="truncate">{elsewhere ? `Open in editor: ${elsewhere}` : 'Open in editor'}</span>
        </Link>
      )}
      {hasEditor && <EditorFolderMenu editor={editor} />}
      {hasEditor && editorFolder && <NewWindowButton look="word" label="Editor in new window" path={editorPagePath(editorFolder.folder, editorFolder.session)} />}
      <NewWindowButton look="word" label="Open in new window" path={`/sessions/${encodeURIComponent(currentSession.id)}`} />
      <OpenShell folders={[currentSession.cwd]} server={serverKey} place="this folder" ticket_key={currentSession.ticket_key} group={currentSession.group_name} />
      {!inChat && <WaitingMail key={`mail ${currentSession.id}`} messages={mail} />}
      <SessionMetadata key={currentSession.id} session={currentSession} />
    </div>
  )

  // The view is what counts: it takes the height that the rows above it leave.
  return (
    <div data-fill-page className={cn('flex h-full flex-col', !titleHidden && !inChat && 'gap-1 md:gap-3')}>
      {oneLine && (
        <div data-chat-header={inChat || undefined} data-pane-bar={IN_PANE || undefined} className={cn('flex h-12 shrink-0 items-center gap-1 border-b border-border bg-background px-1 max-[429px]:gap-0', IN_PANE && 'h-[2.625rem] pl-3 pr-1.5')}>
          {backButton}
          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 items-center gap-1.5">
              {stands && <StateDot tone={LOOKS[stands].tone} label={currentSession?.agent_exited && stands === 'ended' ? 'agent ended' : LOOKS[stands].label} />}
              <h1 className="truncate text-sm font-semibold leading-tight">{title}</h1>
            </div>
            {/* A part that does not fit goes to a second line, which is out of sight. The quota
                stands beside them, so that a long model name does not push it there. */}
            {currentSession && (
              <div className="flex h-4 gap-2 text-xs leading-4 text-muted-foreground">
                <p data-session-setup className="flex h-4 min-w-0 flex-wrap overflow-hidden">
                  <ServerLabel of={sessionId} className="mr-2" />
                  {setupParts(setup, currentSession.harness, currentSession.agent).map((part, i) => (
                    <span key={i} className={i > 0 ? 'whitespace-pre' : 'truncate'}>{i > 0 && ' · '}{part}</span>
                  ))}
                </p>
                <QuotaUsed quota={isAway ? undefined : liveRow?.quota} short className="shrink-0 whitespace-nowrap" />
              </div>
            )}
          </div>
          {viewSwitch}
          {changesButton}
          {sheetButton('icon')}
          {IN_PANE && splitMenu}
          {IN_PANE && <PaneControls onCommand={askCommand} closes="Close, the session keeps running" />}
          {endButton}
        </div>
      )}
      {titleHidden && !oneLine && (
        // The line is lower than a finger needs, for the terminal's sake.
        <div className={aroundTerminal === 'name' ? 'flex h-7 shrink-0 items-center gap-2 px-2' : 'sr-only'}>
          <h1 className="flex min-w-0 flex-1 items-center gap-2 text-sm font-semibold">
            <span className="truncate">{title}</span>
            {aroundTerminal === 'name' && <QuotaUsed quota={isAway ? undefined : liveRow?.quota} short className="shrink-0 whitespace-nowrap text-xs font-normal text-muted-foreground" />}
          </h1>
          <ServerLabel of={sessionId} className="max-w-28" />
          {currentSession && !isAway && <SessionBadge view={stands} agentExited={currentSession.agent_exited} exitCode={currentSession.exit_code} paused={liveRow?.paused} />}
          {aroundTerminal === 'name' && viewSwitch && (
            // The area to tap goes over the corner of the terminal.
            <button
              type="button"
              onClick={() => choose('chat')}
              className="relative z-10 h-6 shrink-0 rounded-sm border border-input bg-card px-2.5 text-xs font-medium after:absolute after:-inset-x-2 after:-top-1 after:h-11 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              Chat
            </button>
          )}
        </div>
      )}
      {!titleHidden && (
        <div data-chat-header={inChat || undefined} className={cn('flex flex-col gap-1 md:gap-3', inChat && 'shrink-0 border-b border-border bg-background px-4 pb-3', inChat && hasSidebar && 'pt-3')}>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <div className="min-w-0 flex-1 basis-60">{heading(true)}</div>
            {changesButton}
            {inChat && currentSession && <ChatTextSize />}
            {viewSwitch}
            {splitMenu}
            {/* Beside the terminal the actions are in view. The switch stays in its place. */}
            <span className="flex items-center">
              {inChat ? sheetButton('icon') : viewSwitch && <span className="hidden w-9 md:block" />}
              {sideButton}
              {endButton}
            </span>
          </div>
          {!inChat && details}
        </div>
      )}
      <Sheet open={sheetForId === sessionId} onOpenChange={(open) => setSheetForId(open ? sessionId : null)}>
        {/* At the top, so that the keyboard does not cover the new name. */}
        <SheetContent
          side="top"
          className="flex max-h-[100dvh] flex-col gap-2 overflow-y-auto p-4 pr-14"
          onCloseAutoFocus={() => sheetButtonRef.current?.focus()}
        >
          <SheetTitle className="text-sm text-muted-foreground">Session actions</SheetTitle>
          <SheetDescription className="sr-only">Rename, restart, resume, attach to or end this session, or leave it.</SheetDescription>
          {heading(false)}
          {inChat && <ChatTextSize className="min-tap-44 self-start" />}
          {aroundTerminal === 'nothing' && !inChat && viewSwitch && <div className="flex">{viewSwitch}</div>}
          {details}
          {titleHidden && (
            <Button
              variant="outline"
              className="gap-2 self-start"
              onClick={() => {
                setSheetForId(null)
                setSideOpen(true)
              }}
            >
              <PanelRight aria-hidden="true" className="h-4 w-4" />
              Files and timeline
            </Button>
          )}
          <nav aria-label="Leave this session" className="flex flex-wrap items-center gap-1 border-t border-border pt-2">
            <BackButton />
            {navItems(healthz).map(({ to, label, icon: Icon }) => (
              <Link key={to} to={to} className={cn(buttonVariants({ variant: 'ghost', size: 'sm' }), 'min-tap-44 gap-2')}>
                <Icon className="h-4 w-4" />
                {label}
              </Link>
            ))}
          </nav>
        </SheetContent>
      </Sheet>
      {currentSession && inChat && !sideOpen && (
        <ChangesCount key={sessionId} sessionId={sessionId} stamp={`${currentSession.state} ${currentSession.updated_at}`} onCount={onCount} />
      )}
      <Sheet open={!side.beside && side.isOpen} onOpenChange={setSideOpen}>
        <SheetContent side="right" className="w-[min(26rem,calc(100vw-2rem))] max-w-none overflow-y-auto pb-safe pt-3">
          <SheetTitle className="px-4 pr-14 text-sm text-muted-foreground">Files and timeline</SheetTitle>
          <SheetDescription className="sr-only">The folder of this session, what changed in it, and what happened.</SheetDescription>
          {sidePanel}
        </SheetContent>
      </Sheet>
      {server?.state === 'online' && serverTrouble(server) && <p role="status" className="shrink-0 break-words border-b border-border px-3 py-1.5 text-xs text-warning-foreground">{serverTrouble(server)}</p>}
      {(loading || navigating) && !currentSession && (
        <div className="text-sm text-muted-foreground animate-pulse">Loading session…</div>
      )}
      {error && !navigating && (
        <div className="flex items-center gap-2 text-sm text-destructive-text">
          <AlertCircle className="h-4 w-4 shrink-0" />
          <span>{error}</span>
        </div>
      )}
      {!loading && !navigating && !error && !currentSession && (
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <AlertCircle className="h-4 w-4 shrink-0" />
          <span>Session not found. It may have been removed.</span>
        </div>
      )}

      <div className={cn('flex flex-1', titleHidden || inChat ? 'min-h-0' : 'min-h-56 gap-3 md:min-h-64')}>
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          {/* In Chat there is no terminal whose size this could change. */}
          {inChat && currentSession && mail.length > 0 && (
            <div className="shrink-0 border-b border-border px-2 py-1">
              <WaitingMail key={`mail ${sessionId}`} messages={mail} />
            </div>
          )}
          {inChat && currentSession && (
            <ChatBoundary key={sessionId} onTerminal={openTerminal}>
            <ChatView
              key={sessionId}
              paused={isAway ? undefined : liveRow?.paused}
              sessionId={sessionId}
              state={currentSession.state}
              ended={currentSession.agent_exited ? agentEndWords(currentSession) : undefined}
              cwd={currentSession.cwd}
              wait={isAway ? undefined : wait}
              isAway={isAway}
              canWrite
              onTerminal={openTerminal}
              besideOpen={besideOpen}
              onBeside={setBesideOpen}
              onSetup={setSetup}
            />
            </ChatBoundary>
          )}
          {/* No Card, and nothing with a filter or a transform: those would keep the full-screen
              terminal inside this panel. */}
          {view === 'terminal' && (
            <div className={cn('flex flex-1 flex-col overflow-hidden border-border bg-card', titleHidden ? 'min-h-0 border-t' : 'min-h-0 rounded-lg border md:p-1')}>
              {/* Without a live terminal the page says why, and opens no connection. */}
              {currentSession && !hasLiveTmuxSession && <NoTerminalState reason={noTerminalReason(currentSession)} />}
              {terminalWire && (
                <WebTerminal
                  key={`${sessionId}:${terminalGeneration}`}
                  connectUrl={terminalWire.connectUrl}
                  subprotocols={terminalWire.subprotocols}
                  checkTerminal={() => checkTerminal(sessionId)}
                  onNoTerminal={rereadSession}
                  loadText={() => getTerminalText(sessionId)}
                  sendPhoto={(photo) => sendTerminalPhoto(sessionId, photo)}
                  onLateNotice={({ text, failed }) =>
                    toast({
                      title: `Photo for ${currentSession ? sessionLabel(currentSession) : sessionId}`,
                      description: text,
                      variant: failed ? 'destructive' : 'default',
                    })
                  }
                  className={cn('min-h-0 flex-1', titleHidden && 'rounded-none border-0')}
                  overlay={<ServersAwayOver of={serverKey} />}
                  touchControl={
                    titleHidden && !IN_PANE && (
                      <>
                        {sheetButton('word')}
                        {backButton}
                      </>
                    )
                  }
                />
              )}
            </div>
          )}
        </div>
        {side.beside && sideOpen && sidePanel && (
          <aside
            aria-label="Files and timeline"
            className={cn('w-80 shrink-0 overflow-y-auto overscroll-contain has-[[data-unfolded]]:w-[min(46%,47.5rem)] 2xl:w-96', inChat ? 'border-l border-border' : 'glass rounded-lg')}
          >
            {sidePanel}
          </aside>
        )}
      </div>

      {currentSession && resumeOpen && (
        <ResumeDialog
          session={currentSession}
          open={true}
          onClose={() => setResumeOpen(false)}
          onToast={toast}
          onSuccess={rereadSession}
        />
      )}
      {restart?.session.id === sessionId && (
        <RestartSessionDialog
          session={restart.session}
          serverName={server?.name}
          onClose={() => setRestart((current) => current === restart ? null : current)}
          onToast={toast}
          onSettled={rereadSession}
          returnFocus={restart.returnFocus}
        />
      )}
      {currentSession && endOpen && (
        <EndSessionDialog
          serverName={server?.name}
          session={currentSession}
          open={true}
          onClose={() => setEndOpen(false)}
          returnFocus={sheetButtonRef}
          onToast={toast}
          onSuccess={(ended) => (ended ? leaveEnded(currentSession.id) : rereadSession())}
        />
      )}
      {currentSession && deleteOpen && (
        <DeleteDialog
          serverName={server?.name}
          session={currentSession}
          open={true}
          onClose={() => setDeleteOpen(false)}
          onToast={toast}
          onSuccess={handleDeleteSuccess}
          onConflict={rereadSession}
        />
      )}
      {currentSession && attachOpen && (
        <AttachDialog
          serverName={server?.name}
          session={currentSession}
          open={true}
          onClose={() => setAttachOpen(false)}
          onToast={toast}
        />
      )}
    </div>
  )
}
