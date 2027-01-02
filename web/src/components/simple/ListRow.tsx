import { Link } from '@tanstack/react-router'
import { SquareTerminal, MoreHorizontal } from 'lucide-react'
import { useRef, type KeyboardEvent, type MouseEvent, type PointerEvent, type ReactNode, type RefObject } from 'react'
import { DepthMark } from '@/components/DepthMark'
import { StateDot } from '@/components/StateDot'
import { TemporaryBadge } from '@/components/TemporaryBadge'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { useOpens } from '@/hooks/useOpens'
import type { ListedSession, ListServer } from '@/hooks/useSessionSource'
import { answerView } from '@/lib/answerView'
import { sessionLine } from '@/lib/sessionLine'
import { sessionLabel } from '@/lib/sessionName'
import { isShell } from '@/lib/sessionKind'
import { isBlocked } from '@/lib/sessionOrder'
import type { Place } from '@/lib/sessionTree'
import { useCanSplit } from '@/lib/workspace/useCanSplit'
import { cn } from '@/lib/utils'
import { waitingCount } from '@/lib/waitingCount'
import { menuButtonLook, type GroupActions } from './GroupMenu'
import { ServerName } from './ServerName'
import { useRowHold } from './useRowHold'
import { hasRowMenu, type MenuAnchor, type MenuFrom } from './useRowMenu'

/** The look of a row, which one without a page has too. */
export const rowLook = (isPhone: boolean) =>
  cn('flex w-full items-start gap-2.5 rounded-xl px-2.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring', isPhone ? 'min-h-[3.75rem] py-2' : 'min-h-[3.25rem] py-1.5')
export const AMBER = 'bg-warning-soft'

/** One step of the indent is 14px. Below a lead, the dot of the first level is that far right of the lead's. */
const indentOf = ({ depth, underLead }: { depth: number; underLead: boolean }) => {
  if (depth === 0) return undefined
  const isFirst = depth === 1
  if (underLead) return isFirst ? 'ml-9' : 'ml-[3.125rem]'
  return isFirst ? 'ml-5' : 'ml-[2.125rem]'
}

interface ListRowProps {
  item: ListedSession
  /** Its server, where there are several. */
  server?: ListServer
  isOpen: boolean
  /** Where it stands in its group: below the group's line, or below the lead. */
  place?: Place<ListedSession> & { underLead: boolean }
  /** It stands with its group in a section that is not its own. */
  isDimmed?: boolean
  /** Folds the group that it leads. */
  chevron?: ReactNode
  /** What can be done with the group that it leads, which its menu has too. */
  group?: GroupActions
  isPhone?: boolean
  tabIndex: number
  /** What opened the menu of this row, while it is open. */
  menuFrom?: MenuFrom
  onMenu: (from: MenuFrom, anchor: MenuAnchor) => void
  onMenuClose: () => void
}

/** ListRow is one session in two lines: its name and how long, and what it asks or did last. */
export function ListRow({ item, server, isOpen, place, isDimmed, chevron, group, isPhone = false, tabIndex, menuFrom, onMenu, onMenuClose }: ListRowProps) {
  const { session, ref, wait, stale } = item
  const name = sessionLabel(session)
  const { tone, state, when, what } = sessionLine(item, server)
  const blocked = isBlocked(item)
  const opens = useOpens(!isPhone)
  const mailCount = !stale && 'mail' in session ? session.mail?.length ?? 0 : 0
  const hasMenu = hasRowMenu(item, group)
  const canSplit = useCanSplit()
  const button = useRef<HTMLButtonElement>(null)
  const showAtButton = () => {
    const rect = button.current?.getBoundingClientRect()
    if (rect) onMenu('button', { x: rect.x, y: rect.y, width: rect.width, height: rect.height })
  }
  // Where there are no tabs and panes the browser's own menu stays.
  const onContextMenu = (event: MouseEvent) => {
    if (!canSplit || !event.currentTarget.contains(event.target as Node)) return
    event.preventDefault()
    onMenu('point', { x: event.clientX, y: event.clientY, width: 0, height: 0 })
  }
  const hold = useRowHold(hasMenu, showAtButton)
  return (
    <div data-row data-session={ref} onContextMenu={hasMenu ? onContextMenu : undefined} data-dimmed={isDimmed || undefined} className={cn('group/row relative mb-px', place && indentOf(place), stale && 'opacity-75')}>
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
          blocked && !isOpen && 'hover:bg-warning-soft hover:shadow-[inset_0_0_0_1px_hsl(var(--warning-border))]',
          isOpen && 'bg-accent shadow-[inset_3px_0_0_hsl(var(--primary)),inset_0_0_0_1px_hsl(var(--telemetry-border))]',
          isOpen && blocked && 'bg-warning-soft shadow-[inset_3px_0_0_hsl(var(--primary)),inset_0_0_0_1px_hsl(var(--warning-border))]',
        )}
      >
        <StateDot tone={tone} label={state} className={isPhone ? 'h-[1.375rem]' : 'h-5'} />
        <span className="min-w-0 flex-1">
          <span className="flex min-w-0 items-center gap-2">
            {place && <DepthMark depth={place.depth} path={[...place.above, item].map((one) => sessionLabel(one.session))} className="-mr-0.5" />}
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
            <TemporaryBadge session={session} className="shrink-0 px-1.5 py-0 text-[11px]" />
            {server && <ServerName server={server} className="max-w-[5.25rem] shrink-0" />}
          </span>
          {mailCount > 0 && (
            <span className="block text-xs text-muted-foreground">{waitingCount(mailCount)}</span>
          )}
        </span>
      </Link>
      {hasMenu && <RowMenuButton buttonRef={button} name={name} isPhone={isPhone} open={menuFrom === 'button'} onOpen={showAtButton} onClose={onMenuClose} />}
    </div>
  )
}

/** The button of the menu, which the list draws. The standalone list gives touch users a direct control. */
function RowMenuButton({ buttonRef, name, isPhone, open, onOpen, onClose }: {
  buttonRef: RefObject<HTMLButtonElement | null>
  name: string
  isPhone: boolean
  open: boolean
  onOpen: () => void
  onClose: () => void
}) {
  const toggle = () => (open ? onClose() : onOpen())
  return (
    <Tip label={`Actions for ${name}`}>
      <Button
        ref={buttonRef}
        data-row-menu
        data-state={open ? 'open' : 'closed'}
        aria-haspopup="menu"
        aria-expanded={open}
        variant="ghost"
        size="sm"
        // The list is one stop of the Tab key: the right arrow leads here.
        tabIndex={isPhone ? 0 : -1}
        aria-label={`Actions for ${name}`}
        className={menuButtonLook(isPhone)}
        onPointerDown={(event: PointerEvent) => {
          if (event.button !== 0 || event.ctrlKey) return
          if (!open) event.preventDefault()
          toggle()
        }}
        onKeyDown={(event: KeyboardEvent) => {
          if (!['Enter', ' ', 'ArrowDown'].includes(event.key)) return
          event.preventDefault()
          if (event.key === 'ArrowDown') onOpen()
          else toggle()
        }}
      >
        <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
      </Button>
    </Tip>
  )
}
