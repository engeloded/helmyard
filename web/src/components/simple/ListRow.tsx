import { Link } from '@tanstack/react-router'
import { MoreHorizontal, SquareTerminal } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { SessionMenuItems, type SessionActionHandlers } from '@/components/SessionActions'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { usePointMenu } from '@/components/workspace/OpenIn'
import { useOpens } from '@/hooks/useOpens'
import type { ListedSession, ListServer } from '@/hooks/useSessionSource'
import { answerView } from '@/lib/answerView'
import { sessionLine } from '@/lib/sessionLine'
import { sessionLabel } from '@/lib/sessionName'
import { isShell } from '@/lib/sessionKind'
import { isBlocked } from '@/lib/sessionOrder'
import { sessionHref } from '@/lib/workspace/address'
import { cn } from '@/lib/utils'
import { waitingCount } from '@/lib/waitingCount'
import { ServerName } from './ServerName'
import { useRowHold } from './useRowHold'

/** The look of a row, which one without a page has too. */
export const rowLook = (isPhone: boolean) =>
  cn('flex w-full items-start gap-2.5 rounded-xl px-2.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring', isPhone ? 'min-h-[3.75rem] py-2' : 'min-h-[3.25rem] py-1.5')
export const AMBER = 'bg-[hsl(var(--signal)/0.09)]'

interface ListRowProps {
  item: ListedSession
  /** Its server, where there are several. */
  server?: ListServer
  isOpen: boolean
  /** It is one of a group, under its line or its lead. */
  isIndented?: boolean
  /** It stands with its group in a section that is not its own. */
  isDimmed?: boolean
  /** Folds the group that it leads. */
  chevron?: ReactNode
  isPhone?: boolean
  tabIndex: number
  actions: SessionActionHandlers
}

/** ListRow is one session in two lines: its name and how long, and what it asks or did last. */
export function ListRow({ item, server, isOpen, isIndented, isDimmed, chevron, isPhone = false, tabIndex, actions }: ListRowProps) {
  const { session, ref, wait, stale } = item
  const name = sessionLabel(session)
  const { tone, state, when, what } = sessionLine(item, server)
  const blocked = isBlocked(item)
  const opens = useOpens(!isPhone)
  const items = (returnFocus?: HTMLElement | null) => <SessionMenuItems session={session} href={sessionHref(ref, wait && answerView(wait).view)} returnFocus={returnFocus} {...actions} />
  const mailCount = !stale && 'mail' in session ? session.mail?.length ?? 0 : 0
  const hasMenu = !stale && session.state !== 'stopping'
  const point = usePointMenu(items)
  const [menuOpen, setMenuOpen] = useState(false)
  if (!hasMenu && menuOpen) setMenuOpen(false)
  const hold = useRowHold(hasMenu, () => setMenuOpen(true))
  return (
    <div data-row data-session={ref} onContextMenu={hasMenu ? point.onContextMenu : undefined} data-dimmed={isDimmed || undefined} className={cn('group/row relative mb-px', isIndented && 'ml-5', stale && 'opacity-75')}>
      {chevron}
      <Link
        to="/sessions/$sessionId"
        params={{ sessionId: ref }}
        search={wait ? answerView(wait) : {}}
        {...opens(isOpen)}
        {...hold}
        data-item={ref}
        data-name={name}
        tabIndex={tabIndex}
        aria-current={isOpen ? 'page' : undefined}
        className={cn(
          rowLook(isPhone),
          chevron && 'pl-8',
          hasMenu && 'pointer-coarse:select-none [-webkit-touch-callout:none]',
          hasMenu && (isPhone ? 'pr-12' : 'pointer-coarse:pr-12'),
          !isOpen && 'hover:bg-foreground/5',
          blocked && AMBER,
          blocked && !isOpen && 'hover:bg-[hsl(var(--signal)/0.15)]',
          isOpen && 'bg-accent shadow-[inset_3px_0_0_hsl(var(--primary)),inset_0_0_0_1px_hsl(var(--telemetry-border))]',
          isOpen && blocked && 'shadow-[inset_3px_0_0_hsl(var(--primary)),inset_0_0_0_1px_hsl(var(--warning-border))]',
        )}
      >
        <StateDot tone={tone} label={state} className={isPhone ? 'h-[1.375rem]' : 'h-5'} />
        <span className="min-w-0 flex-1">
          <span className="flex min-w-0 items-center gap-2">
            {isShell(session) && <SquareTerminal aria-hidden="true" className="-mr-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
            <span className={cn('min-w-0 flex-1 truncate', isDimmed ? 'text-muted-foreground' : 'font-medium', isPhone ? 'text-base leading-[1.375rem]' : 'text-sm leading-5')} title={name}>
              {name}
            </span>
            <span
              className={cn(
                'shrink-0 text-xs tabular-nums',
                blocked ? 'text-warning-foreground' : 'text-muted-foreground',
                !isPhone && 'pointer-fine:group-hover/row:invisible pointer-fine:group-has-[:focus-visible]/row:invisible pointer-fine:group-has-[[data-state=open]]/row:invisible',
              )}
            >
              {when}
            </span>
          </span>
          <span className={cn('flex min-w-0 items-center gap-2', isPhone ? 'text-sm' : 'text-[13px] leading-5')}>
            <span className={cn('min-w-0 flex-1 truncate', blocked ? 'text-foreground' : 'text-muted-foreground')}>{what}</span>
            {server && <ServerName server={server} className="max-w-[5.25rem] shrink-0" />}
          </span>
          {mailCount > 0 && (
            <span className="block text-xs text-muted-foreground">{waitingCount(mailCount)}</span>
          )}
        </span>
      </Link>
      {hasMenu && <RowMenu name={name} isPhone={isPhone} open={menuOpen} onOpenChange={setMenuOpen}>{items()}</RowMenu>}
      {point.menu}
    </div>
  )
}

/** What can be done with the session. The standalone list gives touch users a direct control. */
function RowMenu({ name, isPhone, open, onOpenChange, children }: {
  name: string
  isPhone: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
  children: ReactNode
}) {
  return (
    <DropdownMenu open={open} onOpenChange={onOpenChange}>
      <DropdownMenuTrigger asChild>
        <Tip label={`Actions for ${name}`}>
          <Button
            data-row-menu
            variant="ghost"
            size="sm"
            // The list is one stop of the Tab key: the right arrow leads here.
            tabIndex={isPhone ? 0 : -1}
            aria-label={`Actions for ${name}`}
            className={cn(
              'absolute p-0 text-muted-foreground',
              isPhone ? 'right-0.5 top-2 h-11 w-11' : 'right-1.5 top-0.5 h-7 w-7 opacity-0 focus-visible:opacity-100 focus-visible:ring-offset-0 group-hover/row:opacity-100 group-has-[:focus-visible]/row:opacity-100 data-[state=open]:opacity-100 pointer-coarse:right-0.5 pointer-coarse:top-1 pointer-coarse:h-11 pointer-coarse:w-11 pointer-coarse:opacity-100',
            )}
          >
            <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
