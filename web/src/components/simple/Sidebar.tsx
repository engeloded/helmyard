import { Link, useRouterState } from '@tanstack/react-router'
import { PanelLeftClose, Play, RotateCcw, Search } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { NewWindowButton } from '@/components/NewWindowButton'
import { NavArt, useOverviewInSight } from '@/components/scene/NavArt'
import { Button } from '@/components/ui/button'
import { ModeToggle } from '@/components/ui/mode-toggle'
import { Tip } from '@/components/ui/tip'
import { useSidebarKey } from '@/hooks/useSidebarKey'
import { useLabel } from '@/lib/keys/store'
import { passFocus } from '@/lib/passFocus'
import { isAsked } from '@/lib/isAsked'
import { NARROW_PX, sidebarChoice, useSidebar, useSidebarWidth } from '@/lib/sidebar'
import type { InstallPromptState } from '@/lib/useInstallPrompt'
import { cn } from '@/lib/utils'
import { Brand, isActive, navItems, type NavItem } from '@/routes/Nav'
import { useShell } from '@/routes/shellContext'
import { SidebarSplitMenu } from '@/components/workspace/TabButtons'
import { MoreMenu } from './MoreMenu'
import { Rail } from './Rail'
import { SessionList } from './SessionList'
import { SidebarEdge } from './SidebarEdge'
import { SHORT_SCROLL, SidebarSheet } from './SidebarSheet'
import { WaitNews } from './WaitNews'

interface SidebarProps {
  bell: ReactNode
  install: InstallPromptState
  phone?: boolean
  /** Starts a session, on that server when one is named. */
  onNew: (server?: string, group?: string, returnFocus?: string) => void
}

/** Sidebar keeps the sessions, navigation and app controls beside the page.
 *  It collapses to a column of tiles, and in a narrow window it opens over the page. */
export function Sidebar({ bell, install, onNew, phone }: SidebarProps) {
  const { fits, isOpen } = useSidebar()
  const { hasTabs } = useShell()
  const [isOver, setOver] = useState(false)
  const href = useRouterState({ select: (s) => s.location.href })
  useSidebarKey()
  const choose = (choice: 'open' | 'collapsed') => {
    sidebarChoice.set(choice)
    passFocus('[data-sidebar-toggle]')
  }
  // Opening the first tab can keep the same address, but still replaces the page below.
  useEffect(() => setOver(false), [href, fits, hasTabs])
  return (
    <>
      <aside
        data-sidebar
        data-open={isOpen || undefined}
        aria-label="Sidebar"
        // Nothing moves on the way: a terminal beside it gets its new size once.
        className={cn('relative z-[2] flex h-full shrink-0 flex-col border-r border-border bg-card/70', isOpen ? cn('w-[var(--sidebar-width,16.5rem)] xl:w-[var(--sidebar-width,18rem)]', SHORT_SCROLL) : 'no-scrollbar w-16 overflow-y-auto overscroll-contain py-2')}
      >
        <WaitNews />
        {isOpen ? (
          <Open bell={bell} install={install} onNew={onNew} onCollapse={() => choose('collapsed')} />
        ) : (
          <Rail bell={bell} install={install} phone={phone && !fits} onNew={() => onNew()} onExpand={() => (fits ? choose('open') : setOver(true))} />
        )}
        <SidebarSheet open={isOver && !fits} onOpenChange={setOver} phone={phone}>
          <Open
            install={install}
            phone={phone}
            onNew={(server, group) => {
              setOver(false)
              onNew(server, group, '[data-sidebar-toggle]')
            }}
          />
        </SidebarSheet>
      </aside>
      {isOpen && <SidebarEdge />}
    </>
  )
}

/** With Split there too, New session has room for its picture only in a sidebar this wide. */
const CROWDED_PX = 280

const ROW = 'min-tap-44 flex h-9 items-center gap-3 rounded-xl px-2.5 text-sm font-medium outline-none hover:bg-foreground/5 focus-visible:ring-2 focus-visible:ring-ring'

/** The whole sidebar. Over the page it has the Close button of a sheet in place of Collapse, and the bell
 *  stays where it was. */
function Open({ bell, install, onNew, onCollapse, phone }: Omit<SidebarProps, 'bell'> & { bell?: ReactNode; onCollapse?: () => void }) {
  const label = useLabel()
  const { browser, healthz, openPalette, openResume, hasTabs, snapshot, servers } = useShell()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const isNarrow = useSidebarWidth().width < (hasTabs ? NARROW_PX : CROWDED_PX) && onCollapse !== undefined
  const overview = useOverviewInSight(pathname)
  const pages = navItems(healthz, browser?.canBrowse)
  const link = (item: NavItem, className?: string) => {
    const active = isActive(pathname, item)
    return (
      <Link key={item.to} to={item.to} aria-current={active ? 'page' : undefined} className={cn(ROW, active ? 'bg-accent text-foreground' : 'text-muted-foreground', className)}>
        <item.icon aria-hidden="true" className="h-4 w-4 shrink-0" />
        <span className="truncate">{item.label}</span>
      </Link>
    )
  }
  return (
    <>
      <div className={cn('flex h-14 shrink-0 items-center gap-0.5', onCollapse ? 'pl-3 pr-2' : 'pl-5 pr-14')}>
        {/* The name is never cut: where the row is short of room, the logo makes way for it. */}
        <span data-brand className="min-w-0 flex-1 @container [&_img]:!hidden @[7.25rem]:[&_img]:!block">
          <Brand />
        </span>
        <Tip label={label('Search or start anything', 'palette')}>
          <Button variant="ghost" size="icon" className="h-9 w-9 text-muted-foreground" aria-label="Search or start anything" onClick={openPalette}>
            <Search aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
        {bell}
        {onCollapse && (
          <Tip label="Collapse the sidebar">
            <Button
              variant="ghost"
              size="icon"
              className="h-9 w-9 text-muted-foreground"
              aria-label="Collapse the sidebar"
              data-sidebar-toggle
              // Blurring the roster can scroll this button away before the click lands.
              onMouseDown={(event) => {
                const roster = event.currentTarget.closest('[data-sidebar]')?.querySelector('[data-session-list]')
                if (event.button === 0 && roster?.contains(document.activeElement)) event.preventDefault()
              }}
              onClick={onCollapse}
            >
              <PanelLeftClose aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        )}
      </div>
      {/* The round buttons stand beside New session where its words stay whole, and else share a line
          of their own under it. */}
      <div className="flex shrink-0 flex-wrap gap-1 px-3 pb-2">
        <Button className="h-9 shrink-0 grow-[999] gap-2 px-3" onClick={() => onNew()}>
          {!isNarrow && <Play aria-hidden="true" className="h-4 w-4" />}
          New session
        </Button>
        <div className="flex shrink-0 grow gap-1 [&>[aria-label]]:h-9 [&>[aria-label]]:w-9 [&>[aria-label]]:grow">
          <Tip label="Resume a past conversation">
            <Button variant="outline" size="icon" className="shrink-0" aria-label="Resume a conversation" onClick={openResume}>
              <RotateCcw aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
          <NewWindowButton look="sidebar" label="New window" path="/" />
          {!hasTabs && <SidebarSplitMenu />}
        </div>
      </div>
      {/* The art has the room beside the menu, and no link lies under it. */}
      <div className="flex shrink-0 px-3 pb-2">
        <nav aria-label="Primary" className={cn('min-w-0', overview ? 'flex-1' : 'w-[9.75rem] shrink-0')}>
          {pages.filter((item) => item.to !== '/settings').map((item) => link(item))}
        </nav>
        {!overview && <NavArt lit={isAsked(snapshot, servers)} />}
      </div>
      <div className="flex min-h-0 flex-1 flex-col border-t border-border [@media(max-height:32rem)]:flex-none [@media(max-height:32rem)]:[&_[data-session-list]]:overflow-visible">
        <SessionList onNew={onNew} isPhone={phone} inDrawer={phone} />
      </div>
      <div data-sidebar-foot className="flex shrink-0 items-center border-t border-border py-1.5 pl-3 pr-1.5">
        {pages.filter((item) => item.to === '/settings').map((item) => link(item, 'min-w-0 flex-1'))}
        <ModeToggle />
        <MoreMenu install={install} side="top" />
      </div>
    </>
  )
}
