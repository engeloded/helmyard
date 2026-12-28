import { Link, useRouterState } from '@tanstack/react-router'
import { Play, RotateCcw } from 'lucide-react'
import { buttonVariants } from '@/components/ui/button'
import { LiveNow } from '@/components/LiveNow'
import { cn } from '@/lib/utils'
import { isActive, navItems, type NavItem } from './Nav'
import { useShell } from './shellContext'
import { Tip } from '@/components/ui/tip'

/** Where the dock is: over the end of a page, in the header of a page that needs its whole height,
 *  or in the reach of a thumb on a touch screen. */
export type DockPlace = 'page' | 'header' | 'thumb'

/** With more pages than this a phone's dock has no room for Resume. */
const THUMB_ROOM = 3

/** And with more than this not for every page: the pull requests are then reached from Home, the
 *  search and More. */
const THUMB_PAGES = 4

/** The dock is the app's navigation, with the start of a new session and the way back into a past conversation. */
export function Dock({ place, onNew, onResume, className }: { place: DockPlace; onNew: () => void; onResume: () => void; className?: string }) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const { healthz } = useShell()
  const thumb = place === 'thumb'
  const reach = navItems(healthz).filter((nav: NavItem) => !thumb || !nav.notInReach)
  const items = thumb && reach.length > THUMB_PAGES ? reach.filter((nav: NavItem) => !nav.needsGithub) : reach
  const item = thumb
    ? 'h-[3.25rem] min-w-14 flex-col gap-0.5 rounded-[1.375rem] px-1.5 py-1 text-xs'
    : cn('gap-2', place === 'page' ? 'h-11 px-4' : 'px-3 lg:px-4')
  // Between the two ends of a narrow header there is no room for words.
  const word = place === 'header' ? 'max-lg:sr-only' : undefined
  return (
    <div
      className={cn(
        'dock flex items-center gap-1 rounded-[1.875rem]',
        place === 'header' ? 'p-0.5' : 'dock-floating fixed left-1/2 z-40 -translate-x-1/2 p-1.5',
        place === 'page' && 'bottom-5',
        thumb && 'bottom-[max(env(safe-area-inset-bottom,0px),0.75rem)] max-w-[calc(100vw-1rem)]',
        className,
      )}
    >
      <nav aria-label={thumb ? 'Mobile primary' : 'Primary'} className="flex items-center gap-1">
        {items.map((nav: NavItem) => {
          const Icon = nav.icon
          const active = isActive(pathname, nav)
          return (
            <Tip key={nav.to} label={thumb ? undefined : nav.label}>
              <Link
                to={nav.to}
                aria-current={active ? 'page' : undefined}
                className={cn(buttonVariants({ variant: 'ghost' }), item, active && 'bg-accent')}
              >
                <Icon aria-hidden="true" className={thumb ? 'h-5 w-5' : 'h-4 w-4'} />
                <span className={word}>{(thumb || place === 'header') && nav.short ? nav.short : nav.label}</span>
              </Link>
            </Tip>
          )
        })}
      </nav>
      {!thumb && <LiveNow side={place === 'page' ? 'top' : 'bottom'} />}
      {/* On a phone with every page there is no room left: the New dialog has it too. */}
      {(!thumb || items.length <= THUMB_ROOM) && (
        <Tip label={thumb ? undefined : 'Resume a past conversation'}>
          <button type="button" aria-label="Resume a conversation" onClick={onResume} className={cn(buttonVariants({ variant: 'ghost' }), item)}>
            <RotateCcw aria-hidden="true" className={thumb ? 'h-5 w-5' : 'h-4 w-4'} />
            <span className={word}>Resume</span>
          </button>
        </Tip>
      )}
      <Tip label={thumb ? undefined : 'New session'}>
        <button type="button" aria-label="New session" onClick={onNew} className={cn(buttonVariants(), item, 'glow-live')}>
          <Play aria-hidden="true" className={thumb ? 'h-5 w-5' : 'h-4 w-4'} />
          <span className={word}>New</span>
        </button>
      </Tip>
    </div>
  )
}
