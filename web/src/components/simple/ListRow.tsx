import { Link } from '@tanstack/react-router'
import { SquareTerminal } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { SessionMenuItems, type SessionActionHandlers } from '@/components/SessionActions'
import { StateDot } from '@/components/StateDot'
import { DropdownMenuSeparator } from '@/components/ui/dropdown-menu'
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
import { GroupMenuItems, RowMenu, type GroupActions } from './GroupMenu'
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
  /** What can be done with the group that it leads, which its menu has too. */
  group?: GroupActions
  isPhone?: boolean
  tabIndex: number
  actions: SessionActionHandlers
}

/** ListRow is one session in two lines: its name and how long, and what it asks or did last. */
export function ListRow({ item, server, isOpen, isIndented, isDimmed, chevron, group, isPhone = false, tabIndex, actions }: ListRowProps) {
  const { session, ref, wait, stale } = item
  const name = sessionLabel(session)
  const { tone, state, when, what } = sessionLine(item, server)
  const blocked = isBlocked(item)
  const opens = useOpens(!isPhone)
  const isStopping = session.state === 'stopping'
  const items = (returnFocus?: HTMLElement | null) => (
    <>
      {!isStopping && <SessionMenuItems session={session} href={sessionHref(ref, wait && answerView(wait).view)} returnFocus={returnFocus} {...actions} />}
      {group && (
        <>
          {!isStopping && <DropdownMenuSeparator />}
          <p className="max-w-64 truncate px-2.5 py-1 text-xs text-muted-foreground">{group.title}</p>
          <GroupMenuItems {...group} />
        </>
      )}
    </>
  )
  const mailCount = !stale && 'mail' in session ? session.mail?.length ?? 0 : 0
  const hasMenu = !stale && (!isStopping || group !== undefined)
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
