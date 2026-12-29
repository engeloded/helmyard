import { Link, useRouterState } from '@tanstack/react-router'
import { PanelLeftClose, Play, RotateCcw, Search } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { ModeToggle } from '@/components/ui/mode-toggle'
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/components/ui/sheet'
import { Tip } from '@/components/ui/tip'
import { useSidebarKey } from '@/hooks/useSidebarKey'
import { SHORTCUT } from '@/lib/shortcut'
import { passFocus } from '@/lib/passFocus'
import { sidebarChoice, useSidebar } from '@/lib/sidebar'
import type { InstallPromptState } from '@/lib/useInstallPrompt'
import { cn } from '@/lib/utils'
import { Brand, isActive, navItems, type NavItem } from '@/routes/Nav'
import { useShell } from '@/routes/shellContext'
import { NewTabButton, SidebarSplitMenu } from '@/components/workspace/TabButtons'
import { MoreMenu } from './MoreMenu'
import { Rail } from './Rail'
import { SessionList } from './SessionList'
import { WaitNews } from './WaitNews'

// In short windows the whole sidebar scrolls, including the controls above and below the list.
const SHORT_SCROLL = '[@media(max-height:32rem)]:overflow-y-auto [@media(max-height:32rem)]:overscroll-contain'

interface SidebarProps {
  back?: ReactNode
  bell: ReactNode
  install: InstallPromptState
  /** Starts a session, on that server when one is named. */
  onNew: (server?: string) => void
}

/** Sidebar keeps the sessions, navigation and app controls beside the page.
 *  It collapses to a column of tiles, and in a narrow window it opens over the page. */
export function Sidebar({ back, bell, install, onNew }: SidebarProps) {
  const { fits, isOpen } = useSidebar()
  const { hasTabs } = useShell()
  const [isOver, setOver] = useState(false)
  const hasChosen = useRef(false)
  const href = useRouterState({ select: (s) => s.location.href })
  useSidebarKey()
  const choose = (choice: 'open' | 'collapsed') => {
    sidebarChoice.set(choice)
    passFocus('[data-sidebar-toggle]')
  }
  // Opening the first tab can keep the same address, but still replaces the page below.
  useEffect(() => setOver(false), [href, fits, hasTabs])
  return (
    <aside
      data-sidebar
      aria-label="Sidebar"
      // Nothing moves on the way: a terminal beside it gets its new size once.
      className={cn('relative z-[2] flex h-full shrink-0 flex-col border-r border-border bg-card/70', isOpen ? cn('w-[16.5rem] xl:w-72', SHORT_SCROLL) : 'no-scrollbar w-16 overflow-y-auto overscroll-contain py-2')}
    >
      <WaitNews />
      {back && <div className="flex shrink-0 px-2 empty:hidden">{back}</div>}
      {isOpen ? (
        <Open bell={bell} install={install} onNew={onNew} onCollapse={() => choose('collapsed')} />
      ) : (
        <Rail bell={bell} install={install} onNew={() => onNew()} onExpand={() => (fits ? choose('open') : setOver(true))} />
      )}
      <Sheet open={isOver && !fits} onOpenChange={setOver}>
        <SheetContent
          side="left"
          className={cn('flex w-72 max-w-none flex-col p-0', SHORT_SCROLL)}
          // One Escape closes it from anywhere in it: a tip that shows would take the first one, and the
          // list sends the focus to the page, which it cannot reach from here. A menu in it is drawn
          // elsewhere and has its own.
          onKeyDownCapture={(event) => {
            if (event.key !== 'Escape' || !(event.target instanceof Node) || !event.currentTarget.contains(event.target)) return
            event.stopPropagation()
            setOver(false)
          }}
          // Else the focus is lost, since no SheetTrigger opened it. It goes to the page that was chosen,
          // and not to a message box there: on a tablet that would open the keyboard.
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            passFocus(hasChosen.current ? '#main-content' : '[data-sidebar-toggle]')
            hasChosen.current = false
          }}
          // The open session has the address of the page below, so that nothing changes there.
          onClick={(event) => {
            const isNewTab = event.ctrlKey || event.metaKey || event.shiftKey
            if (!isNewTab && event.target instanceof Element && event.target.closest('a')) {
              hasChosen.current = true
              setOver(false)
            }
          }}
        >
          <SheetTitle className="sr-only">Sidebar</SheetTitle>
          <SheetDescription className="sr-only">Your sessions and the pages of Helmyard.</SheetDescription>
          <Open
            install={install}
            onNew={(server) => {
              setOver(false)
              onNew(server)
            }}
          />
        </SheetContent>
      </Sheet>
    </aside>
  )
}

const ROW = 'min-tap-44 flex h-9 items-center gap-3 rounded-xl px-2.5 text-sm font-medium outline-none hover:bg-foreground/5 focus-visible:ring-2 focus-visible:ring-ring'

/** The whole sidebar. Over the page it has the Close button of a sheet in place of Collapse, and the bell
 *  stays where it was. */
function Open({ bell, install, onNew, onCollapse }: Omit<SidebarProps, 'bell'> & { bell?: ReactNode; onCollapse?: () => void }) {
  const { healthz, openPalette, openResume, hasTabs } = useShell()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const pages = navItems(healthz)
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
        <span className="min-w-0 flex-1 truncate">
          <Brand />
        </span>
        {!hasTabs && <NewTabButton />}
        <Tip label={`Search or start anything (${SHORTCUT})`}>
          <Button variant="ghost" size="icon" className="h-9 w-9 text-muted-foreground" aria-label="Search or start anything" onClick={openPalette}>
            <Search aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
        {bell}
        {onCollapse && (
          <Tip label="Collapse the sidebar">
            <Button variant="ghost" size="icon" className="h-9 w-9 text-muted-foreground" aria-label="Collapse the sidebar" data-sidebar-toggle onClick={onCollapse}>
              <PanelLeftClose aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        )}
      </div>
      <div className="flex shrink-0 gap-1.5 px-3 pb-2">
        <Button className="min-w-0 flex-1 gap-2" onClick={() => onNew()}>
          <Play aria-hidden="true" className="h-4 w-4" />
          New session
        </Button>
        <Tip label="Resume a past conversation">
          <Button variant="outline" size="icon" className="shrink-0" aria-label="Resume a conversation" onClick={openResume}>
            <RotateCcw aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
        {!hasTabs && <SidebarSplitMenu />}
      </div>
      <nav aria-label="Primary" className="shrink-0 px-3 pb-2">
        {pages.filter((item) => item.to !== '/settings').map((item) => link(item))}
      </nav>
      <div className="flex min-h-0 flex-1 flex-col border-t border-border [@media(max-height:32rem)]:flex-none [@media(max-height:32rem)]:[&_[data-session-list]]:overflow-visible">
        <SessionList onNew={onNew} />
      </div>
      <div className="flex shrink-0 items-center border-t border-border py-1.5 pl-3 pr-1.5">
        {pages.filter((item) => item.to === '/settings').map((item) => link(item, 'min-w-0 flex-1'))}
        <ModeToggle />
        <MoreMenu install={install} side="top" />
      </div>
    </>
  )
}
