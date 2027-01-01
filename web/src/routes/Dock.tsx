import { Link, useRouterState } from '@tanstack/react-router'
import { Play, RotateCcw } from 'lucide-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { FEW_PAGES, isActive, navItems, type NavItem } from './Nav'
import { useShell } from './shellContext'

/** Beyond these pages the dock leaves Pull requests to Home, Search and More. */
const MOST_PAGES = 4

const ITEM = 'h-[3.25rem] min-w-14 flex-col gap-0.5 rounded-[1.375rem] px-1.5 py-1 text-xs'
const ICON = 'h-5 w-5'

/** The dock is the navigation in the reach of a thumb, where there is no sidebar. It also starts a new session and
 *  leads back into a past conversation. */
export function Dock({ onNew, onResume, className }: { onNew: () => void; onResume: () => void; className?: string }) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const { browser, healthz } = useShell()
  const reach = navItems(healthz, browser?.canBrowse).filter((nav: NavItem) => !nav.notInReach)
  const items = reach.length > MOST_PAGES ? reach.filter((nav: NavItem) => !nav.needsGithub) : reach
  return (
    <div
      className={cn(
        'dock dock-floating fixed bottom-[max(env(safe-area-inset-bottom,0px),0.75rem)] left-1/2 z-40 flex max-w-[calc(100vw-1rem)] -translate-x-1/2 items-center gap-1 rounded-[1.875rem] p-1.5',
        className,
      )}
    >
      <nav aria-label="Mobile primary" className="flex items-center gap-1">
        {items.map((nav: NavItem) => {
          const Icon = nav.icon
          const active = isActive(pathname, nav)
          return (
            <Link key={nav.to} to={nav.to} aria-current={active ? 'page' : undefined} className={cn(buttonVariants({ variant: 'ghost' }), ITEM, active && 'bg-accent')}>
              <Icon aria-hidden="true" className={ICON} />
              <span>{nav.short ?? nav.label}</span>
            </Link>
          )
        })}
      </nav>
      {/* With every page there is no room left: the New dialog has it too. */}
      {items.length <= FEW_PAGES && (
        <button type="button" aria-label="Resume a conversation" onClick={onResume} className={cn(buttonVariants({ variant: 'ghost' }), ITEM)}>
          <RotateCcw aria-hidden="true" className={ICON} />
          <span>Resume</span>
        </button>
      )}
      <button type="button" aria-label="New session" onClick={onNew} className={cn(buttonVariants(), ITEM, 'glow-live')}>
        <Play aria-hidden="true" className={ICON} />
        <span>New</span>
      </button>
    </div>
  )
}
