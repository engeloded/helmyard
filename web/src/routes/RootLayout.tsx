import { Outlet, useRouterState } from '@tanstack/react-router'
import { MoreHorizontal, Search } from 'lucide-react'
import { useEffect, useState, type CSSProperties } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ChromiumUpdateDialog } from '@/components/browser/ChromiumUpdateDialog'
import { Canopy } from '@/components/Canopy'
import { DaemonBadge } from '@/components/DaemonBadge'
import { DaemonDownOverlay } from '@/components/DaemonDownOverlay'
import { LaunchDialog } from '@/components/LaunchDialog'
import { ResumePicker } from '@/components/ResumePicker'
import { awayServers, ServersAway } from '@/components/ServersAway'
import { LogoutButton } from '@/components/LogoutButton'
import { InstallAppButton } from '@/components/InstallAppButton'
import { InstallNudge } from '@/components/InstallNudge'
import { NewWindowButton } from '@/components/NewWindowButton'
import { NewWindowMenu } from '@/components/NewWindowMenu'
import { CommandPalette } from '@/components/palette/CommandPalette'
import { NotificationBell } from '@/components/advanced/NotificationBell'
import { ModeToggle } from '@/components/ui/mode-toggle'
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/components/ui/sheet'
import { Sidebar } from '@/components/simple/Sidebar'
import { PhoneSessions } from '@/components/simple/PhoneSessions'
import { WaitNews } from '@/components/simple/WaitNews'
import { ToastProvider } from '@/components/ui/toast'
import { DropLayer } from '@/components/workspace/DropLayer'
import { HeaderSplitMenu } from '@/components/workspace/TabButtons'
import { PaneBar } from '@/components/workspace/PaneBar'
import { TabBar } from '@/components/workspace/TabBar'
import { Workspace } from '@/components/workspace/Workspace'
import { Toaster } from '@/components/Toaster'
import { useKeysPage } from '@/hooks/useKeysPage'
import { usePaletteKey } from '@/hooks/usePaletteKey'
import { useDaemonLiveness } from '@/hooks/useDaemonLiveness'
import { useSessionsDerived } from '@/hooks/useSessionsDerived'
import { useFleet } from '@/hooks/useFleet'
import { useSeen } from '@/hooks/useSeen'
import { useLoginState } from '@/hooks/useLoginState'
import { useToast } from '@/hooks/useToast'
import { EDITOR_UPDATE_PROGRESS, useEditorUpdatePrompt } from '@/hooks/useEditorUpdatePrompt'
import { HELMYARD_UPDATE_PROGRESS, useUpdatePrompt } from '@/hooks/useUpdatePrompt'
import { useWorkspace } from '@/hooks/useWorkspace'
import { useBrowserRuntime } from '@/hooks/useBrowserRuntime'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { TYPED_INTO, useHeightAboveKeyboard } from '@/lib/useHeightAboveKeyboard'
import { useShortTouchScreen } from '@/lib/useShortTouchScreen'
import { useInstallPrompt } from '@/lib/useInstallPrompt'
import { useSetupOffer } from '@/hooks/useSetupOffer'
import { SW_UPDATE_OFFER, useSwUpdatePrompt } from '@/lib/useSwUpdatePrompt'
import { SIDEBAR_PX, SidebarWidth, useSidebar } from '@/lib/sidebar'
import { useSidebarLayout } from '@/lib/view'
import { serverOf } from '@/lib/serverRef'
import { cn } from '@/lib/utils'
import { useLabel } from '@/lib/keys/store'
import { loadKeys } from '@/lib/keys/sync'
import { followHashLink } from '@/lib/hashLink'
import { setPalette } from '@/lib/palette'
import { IN_PANE } from '@/lib/workspace/pane'
import { BackButton, useSystemBack } from './BackButton'
import { Dock } from './Dock'
import { Brand, FEW_PAGES, navItems } from './Nav'
import { isQuestion } from '@/lib/sessionState'
import { PaneShell } from './PaneShell'
import { ShellContext, type ShellState } from './shellContext'
import { Tip } from '@/components/ui/tip'

/** The login page stands alone; every other page is inside the shell, and needs the login. */
export function RootLayout() {
  // By the page that is drawn: the address changes first, while the page before still needs the shell.
  const isLogin = useRouterState({ select: (s) => s.matches.at(-1)?.pathname === '/login' })
  return isLogin ? <Outlet /> : <LoggedIn />
}

function LoggedIn() {
  const login = useLoginState()
  if (login !== 'in') {
    return <div className="flex h-full w-full items-center justify-center bg-background text-muted-foreground">Connecting…</div>
  }
  return IN_PANE ? <PaneShell /> : <Shell />
}

/** After this long without the daemon, an update does not explain it any more: it has a minute to
 *  answer, and the older version another one. */
const LONGEST_UPDATE_S = 240
// Keep update progress and the service worker's Reload action ahead of the Chromium dialog.
const CHROMIUM_BLOCKING_TOASTS = new Set([
  HELMYARD_UPDATE_PROGRESS, EDITOR_UPDATE_PROGRESS, SW_UPDATE_OFFER,
])

// The shell keeps the daemon's liveness and the live snapshot across pages, and draws the header
// and the dock around them.
function Shell() {
  const { status: daemonStatus, healthz, lastContactAgo } = useDaemonLiveness()
  const { snapshot: own, loading, error, usingPoll, reconnects } = useSessionsDerived()
  const { snapshot: fleet, servers, selfName, refreshServers, retryServer } = useFleet(own)
  // Above every page, so that all of them agree on what has been seen.
  const snapshot = useSeen(fleet, servers, healthz?.alerts?.seen_within_minutes)
  const { toasts, toast, dismiss } = useToast()
  // A new version is offered, never loaded by itself: a terminal would lose its state.
  useSwUpdatePrompt(toast, reconnects)
  useUpdatePrompt(healthz?.update, toast, dismiss)
  useEditorUpdatePrompt(healthz?.editor_update, toast, dismiss)
  // The daemon is away for a moment while it updates itself, which the prompt tells.
  const isUpdating = healthz?.update?.job?.running === true && (lastContactAgo ?? 0) < LONGEST_UPDATE_S

  useEffect(() => setPalette(healthz?.palette), [healthz?.palette])

  // The server that the dialog starts with, '' for this one.
  const [launchOn, setLaunchOn] = useState<{ server: string; returnFocus?: string } | null>(null)
  const launch = (server = '', returnFocus?: string) => setLaunchOn({ server, returnFocus })
  const [resumeOpen, setResumeOpen] = useState(false)
  const palette = usePaletteKey()
  const label = useLabel()
  useKeysPage()
  // A pane has them from its window, by what this browser keeps.
  useEffect(() => void loadKeys(), [])
  // With tabs and panes the pages are in frames beside the sidebar.
  const workspace = useWorkspace({ toast, openPalette: palette.open, openResume: () => setResumeOpen(true) })
  useSystemBack()
  const pathname = useRouterState({ select: (s) => s.location.pathname })

  useSetupOffer(healthz?.setup === true)

  // Canonical touch-shell predicate: mobile-width viewport OR a coarse primary
  // pointer (useCoarsePointer = isMobile || pointer-coarse — see
  // src/lib/useCoarsePointer.ts). This is the ONE check the shell performs to
  // decide whether the dock is in the reach of a thumb and the header keeps an overflow sheet —
  // a touch-first device at md+ width (tablet, touch laptop) gets the touch
  // shell too, not just a narrow phone (a CSS-only `md:` breakpoint would miss
  // that case). Do NOT also check useIsMobile directly here — useCoarsePointer
  // already composes it, so `useCoarsePointer() || useIsMobile()` would be
  // redundant.
  const sidebarLayout = useSidebarLayout()
  const hasSidebar = workspace.isActive || sidebarLayout
  const sidebar = useSidebar()
  const touchShell = useCoarsePointer()
  const showMobileShell = touchShell && !hasSidebar
  const browser = useBrowserRuntime(touchShell)
  const editorUpdating = healthz?.editor_update?.job?.running === true
  const offerChromium = !touchShell && daemonStatus === 'up' && !isUpdating && !editorUpdating &&
    !toasts.some(({ id }) => CHROMIUM_BLOCKING_TOASTS.has(id))

  // While the user types into the terminal with an on-screen keyboard, the shell ends above that
  // keyboard. On a touch screen the header and the tabs give their height to a live terminal or a chat; the page
  // then offers the ways out (SessionDetailPage).
  const heightAboveKeyboard = useHeightAboveKeyboard(TYPED_INTO)
  const typingInTerminal = heightAboveKeyboard !== null
  const isShort = useShortTouchScreen()
  const aroundTerminal = isShort || typingInTerminal ? 'nothing' : showMobileShell ? 'name' : 'page'
  const compact = aroundTerminal !== 'page'
  const shellStyle: CSSProperties & Record<'--visible-height', string | undefined> = {
    '--visible-height': typingInTerminal ? `${heightAboveKeyboard}px` : undefined,
  }

  // Full-height pages have the dock in the header. On a phone the editor also takes the header's place.
  const routeId = useRouterState({ select: (s) => s.matches.at(-1)?.routeId })
  const isSession = routeId === '/sessions/$sessionId'
  const isBrowser = routeId === '/browser'
  const fillsPage = isSession || routeId === '/editor' || isBrowser
  const editorOpen = routeId === '/editor' && !!healthz?.editor?.running
  const showHeader = !hasSidebar && !(showMobileShell && editorOpen)

  // Shared PWA install-prompt state. Called ONCE here so the desktop inline
  // button and the mobile overflow Sheet row read the same deferred prompt —
  // neither mounts its own listener. Without sharing, the Sheet's lazy-mounted
  // content would miss the beforeinstallprompt event entirely (it fires once,
  // typically before the user opens the overflow), and a dismissal on one
  // instance would not clear the other's state.
  const installPrompt = useInstallPrompt(toast)

  // Secondary controls share the More sheet in the touch header. Close it when the layout changes.
  const [overflowOpen, setOverflowOpen] = useState(false)
  useEffect(() => {
    if (!showMobileShell) setOverflowOpen(false)
  }, [showMobileShell])

  const isAnyAway = awayServers(servers).length > 0
  const shell: ShellState = {
    daemonStatus,
    healthz,
    browser,
    lastContactAgo,
    snapshot,
    servers,
    selfName,
    refreshServers,
    retryServer,
    loading,
    error,
    usingPoll,
    aroundTerminal,
    hasTabs: workspace.isActive,
    installPrompt,
    toast,
    openPalette: palette.open,
    openResume: () => setResumeOpen(true),
  }

  const bell = <NotificationBell daemon={`${reconnects}|${healthz?.alerts?.push}`} github={healthz?.github} pulls={snapshot?.pulls?.updated_at} waits={snapshot?.needs_you} servers={servers} selfName={selfName} />

  // The page keeps its place when the window changes size, so that a change in layout loses
  // neither the open session nor what was typed.
  return (
    <ShellContext.Provider value={shell}>
      <ToastProvider>
        {/* Skip-link — the FIRST focusable element in the shell. Invisible until
            focused (keyboard Tab from a fresh page load); jumps straight to
            <main id="main-content"> so a keyboard/screen-reader user never has
            to tab through the header's controls on every route. */}
        <a
          href="#main-content"
          onClick={followHashLink}
          className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[300] focus:min-h-[2.75rem] focus:min-w-[2.75rem] focus:rounded-md focus:bg-primary focus:px-4 focus:py-2 focus:text-sm focus:font-medium focus:text-primary-foreground"
        >
          Skip to main content
        </a>
        <div
          className="group/shell peer/shell flex h-[var(--visible-height,100%)] w-full max-w-[100vw] atmosphere overflow-hidden text-foreground"
          data-needs-you={snapshot?.needs_you?.some((wait) => isQuestion(wait) && (servers?.find(({ key }) => key === serverOf(wait.key))?.state ?? 'online') === 'online') || undefined}
          style={shellStyle}
        >
          <Canopy />
          {hasSidebar && <Sidebar bell={bell} install={installPrompt} onNew={launch} phone={touchShell} />}
          {!hasSidebar && <WaitNews />}
          <div className="flex h-full min-w-0 flex-1 flex-col overflow-hidden">
            {showMobileShell && editorOpen && (
              <header className="shrink-0 border-b border-border bg-background px-3 pt-[env(safe-area-inset-top)]">
                <div className="flex h-11 items-center gap-2">
                  <BackButton iconOnly />
                  <span className="text-sm font-semibold">Editor</span>
                </div>
              </header>
            )}
            {showHeader && (
              <header
                className={cn(
                  'relative z-10 grid h-14 shrink-0 items-center',
                  showMobileShell ? 'grid-cols-[minmax(0,1fr)_auto] gap-1' : fillsPage
                    ? 'grid-cols-[minmax(max-content,1fr)_auto_minmax(max-content,1fr)] gap-1 xl:gap-3'
                    : 'grid-cols-[1fr_auto_1fr] gap-3',
                  showMobileShell ? 'px-3' : 'px-3 xl:px-6',
                  compact && 'group-has-[[data-terminal],[data-chat-header]]/shell:hidden',
                )}
              >
                <div className="group/header-start flex min-w-0 items-center gap-2">
                  <BackButton />
                  {showMobileShell && <PhoneSessions onNew={(server) => launch(server, '[data-phone-sessions]')} />}
                  <span className={cn(showMobileShell && (pathname === '/' ? 'hidden min-[380px]:inline group-has-[button[aria-label=Back]]/header-start:hidden' : 'hidden'), !showMobileShell && fillsPage && (navItems(healthz, browser.canBrowse).length > FEW_PAGES ? 'max-2xl:sr-only' : 'max-xl:sr-only'))}>
                    <Brand />
                  </span>
                </div>
                {!showMobileShell && (fillsPage ? <Dock place="header" onNew={() => launch()} onResume={shell.openResume} /> : <span />)}
                <div className={cn('flex items-center justify-end', showMobileShell ? 'gap-1' : 'lg:gap-1')}>
                  <Tip label={label('Search or start anything', 'palette')}>
                    <Button variant="ghost" size="icon" className="text-muted-foreground" aria-label="Search or start anything" onClick={palette.open}>
                      <Search aria-hidden="true" className="h-5 w-5" />
                    </Button>
                  </Tip>
                  {bell}
                  {!showMobileShell && (
                    <>
                      {!isSession && <HeaderSplitMenu />}
                      <NewWindowMenu />
                      <ModeToggle />
                      <LogoutButton toast={toast} />
                      <InstallAppButton {...installPrompt} />
                      <span className="px-2">
                        <DaemonBadge status={daemonStatus} polling={usingPoll} />
                      </span>
                    </>
                  )}
                  {showMobileShell && (
                    <div className="flex items-center gap-2">
                      <Sheet open={overflowOpen} onOpenChange={setOverflowOpen}>
                        <Tip label="More controls">
                          <Button
                            variant="ghost"
                            size="sm"
                            className="min-tap-44 h-8 w-8 shrink-0 p-0"
                            aria-label="More controls"
                            aria-pressed={overflowOpen}
                            onClick={() => setOverflowOpen(true)}
                          >
                            <MoreHorizontal className="h-4 w-4" />
                          </Button>
                        </Tip>
                        <SheetContent side="bottom" className="flex flex-col gap-0 p-0 pb-safe">
                          <SheetTitle className="px-4 pt-4 text-base font-semibold text-foreground">
                            More
                          </SheetTitle>
                          <SheetDescription className="sr-only">
                            Secondary controls: theme, daemon status, install.
                          </SheetDescription>
                          <div className="flex flex-col divide-y divide-border">
                            <div className="flex items-center justify-between gap-3 px-4 py-3">
                              <span className="text-sm text-muted-foreground">Theme</span>
                              <ModeToggle />
                            </div>
                            <div className="flex items-center justify-between gap-3 px-4 py-3">
                              <span className="text-sm text-muted-foreground">Daemon</span>
                              <DaemonBadge status={daemonStatus} />
                            </div>
                            {usingPoll && (
                              <div className="flex items-center justify-between gap-3 px-4 py-3">
                                <span className="text-sm text-muted-foreground">Status</span>
                                <Badge variant="muted" className="gap-1 text-xs">
                                  <span className="inline-block h-2 w-2 rounded-full bg-muted-foreground animate-pulse" />
                                  polling
                                </Badge>
                              </div>
                            )}
                            {/* variant="row" makes InstallAppButton own the entire row
                                (label + button) and return null for the whole row when
                                install is unavailable — so unsupported browsers
                                (iOS Safari, desktop FF) never paint an empty row or a
                                stray divider. Shares the same installPrompt state as
                                the desktop button so the Sheet shows install exactly
                                when the desktop would. */}
                            <InstallAppButton variant="row" {...installPrompt} />
                            <NewWindowButton look="row" label="Open in new window" />
                            <div className="flex items-center justify-between gap-3 px-4 py-3">
                              <span className="text-sm text-muted-foreground">This browser</span>
                              <LogoutButton toast={toast} />
                            </div>
                          </div>
                        </SheetContent>
                      </Sheet>
                    </div>
                  )}
                </div>
              </header>
            )}

            {(pathname !== '/' || workspace.isActive) && <InstallNudge {...installPrompt} />}
            {/* Over a terminal it lies in there instead: here it would resize the agent. */}
            <ServersAway className={cn('group-has-[[data-terminal]]/shell:hidden', !showHeader && 'pt-[env(safe-area-inset-top)]', compact && 'group-has-[[data-chat]]/shell:pt-[env(safe-area-inset-top)]')} />

            {/* A terminal and a chat say themselves that they are not connected, and stay readable.
                The settings page waits for a restart that it asked for. */}
            {daemonStatus === 'down' && !isUpdating && !workspace.isActive && (
              <div className="group-has-[[data-terminal],[data-chat],[data-restarting]]/shell:hidden">
                <DaemonDownOverlay lastContactAgo={lastContactAgo} />
              </div>
            )}

            {workspace.question}
            {workspace.canSplit && <DropLayer desk={workspace.desk} />}
            {(workspace.isActive || (workspace.canSplit && !showMobileShell)) && <TabBar desk={workspace.desk} />}
            {workspace.isActive && <Workspace desk={workspace.desk} onNew={() => launch()} />}
            {!workspace.isActive && <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              {hasSidebar && !isSession && !isBrowser && !editorOpen && <PaneBar back={<BackButton iconOnly />} />}
              <main
                id="main-content"
                tabIndex={-1}
                className={cn(
                  // Positioned, so that the hidden labels inside scroll along and do not lengthen the page.
                  'relative min-w-0 flex-1 outline-none overflow-y-auto overflow-x-hidden overscroll-none',
                  !editorOpen && (showMobileShell ? 'px-3 pt-2' : hasSidebar ? (fillsPage ? 'px-4 pb-4 pt-3' : 'px-6 pb-8 pt-6') : fillsPage ? 'px-4 pb-4 pt-1' : 'px-6 pb-[var(--dock-space)] pt-4'),
                  // The end of a page clears the dock, and the editor ends above it.
                  showMobileShell && pathname !== '/setup' && 'pb-[var(--dock-space)]',
                  // A chat goes to the edges.
                  !compact && 'group-has-[[data-chat]]/shell:px-0',
                  !showMobileShell && 'group-has-[[data-chat]]/shell:pb-0',
                  hasSidebar && !compact && 'group-has-[[data-chat]]/shell:pt-0',
                  compact && isAnyAway && 'group-has-[[data-chat]]/shell:!pt-0',
                  compact && 'group-has-[[data-terminal],[data-chat]]/shell:p-[env(safe-area-inset-top)_env(safe-area-inset-right)_0px_env(safe-area-inset-left)]',
                )}
                style={{ WebkitOverflowScrolling: 'touch' }}
              >
                {/* A page marked data-fill-page gets the whole area and lays out its own height. */}
                <div className="mx-auto w-full max-w-7xl has-[>[data-fill-page]]:h-full has-[>[data-fill-page]]:max-w-none">
                  <SidebarWidth.Provider value={hasSidebar ? SIDEBAR_PX[sidebar.isOpen ? 'open' : 'collapsed'] : null}>
                    <Outlet />
                  </SidebarWidth.Provider>
                </div>
              </main>
            </div>}
          </div>
        </div>

        {/* The floating dock. It is at the root of the shell, so that no transformed ancestor holds it. */}
        {/* The setup of a new install has its own ways on and out, which the dock would cover. */}
        {!hasSidebar && (showMobileShell || !fillsPage) && pathname !== '/setup' && (
          <Dock
            place={showMobileShell ? 'thumb' : 'page'}
            onNew={() => launch()}
            onResume={shell.openResume}
            className={compact ? 'peer-has-[[data-terminal],[data-chat]]/shell:hidden' : undefined}
          />
        )}

        {palette.isOpen && <CommandPalette onClose={palette.close} onNew={() => launch()} onResume={shell.openResume} />}
        {launchOn !== null && <LaunchDialog {...launchOn} onClose={() => setLaunchOn(null)} />}
        {resumeOpen && <ResumePicker onClose={() => setResumeOpen(false)} />}

        <ChromiumUpdateDialog browser={browser} enabled={offerChromium} toast={toast} />
        {/* Toasts — app-global, owned by the shell */}
        <Toaster toasts={toasts} onDismiss={dismiss} />
      </ToastProvider>
    </ShellContext.Provider>
  )
}
