import { Link } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { StateDot } from '@/components/StateDot'
import { useOpens } from '@/hooks/useOpens'
import type { ListedSession, ListServer } from '@/hooks/useSessionSource'
import { answerView } from '@/lib/answerView'
import { countOf, isBlocked, marksOf, marksText, type ListSection, type SectionKey } from '@/lib/sessionOrder'
import { LOOKS, type SessionView } from '@/lib/sessionState'
import { cn } from '@/lib/utils'
import { GroupMenuItems, RowMenu, type GroupActions } from './GroupMenu'
import { AMBER } from './ListRow'
import { ServerName } from './ServerName'

const MARK_LOOKS: Record<SectionKey, SessionView> = { 'needs you': 'needs_you', finished: 'finished', live: 'running', idle: 'idle', away: 'away' }

const FOCUS = 'outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring'
const lineLook = (isPhone: boolean, isOpen: boolean, amber: boolean) =>
  cn(
    'flex w-full items-center gap-2 rounded-xl px-2.5 text-left',
    isPhone ? 'min-h-12 text-sm' : 'min-h-[2.125rem] text-[13px]',
    !isOpen && 'hover:bg-foreground/5',
    amber && AMBER,
    amber && !isOpen && 'hover:bg-[hsl(var(--signal)/0.15)]',
    isOpen && 'bg-accent shadow-[inset_0_0_0_1px_hsl(var(--telemetry-border))]',
    isOpen && amber && 'shadow-[inset_0_0_0_1px_hsl(var(--warning-border))]',
  )

const Chevron = ({ isOpen }: { isOpen: boolean }) => (
  <ChevronRight aria-hidden="true" className={cn('h-3.5 w-3.5 shrink-0 motion-safe:transition-transform', isOpen && 'rotate-90')} />
)

/** What a folded group has inside: a dot and a count for each state. */
function Marks({ items, className }: { items: ListedSession[]; className?: string }) {
  const marks = marksOf(items)
  return (
    <span className={cn('ml-auto flex shrink-0 items-center gap-2 text-xs font-normal tabular-nums', className)} title={marksText(marks)}>
      <span aria-hidden="true" className="flex items-center gap-2">
        {marks.map(({ section, count }) => (
          <span key={section} className={cn('flex items-center gap-1', section === 'needs you' ? 'text-warning-foreground' : 'text-muted-foreground')}>
            <StateDot tone={LOOKS[MARK_LOOKS[section]].tone} label="" />
            {count}
          </span>
        ))}
      </span>
      <span className="sr-only">, {marksText(marks)}</span>
    </span>
  )
}

/** The title of a section, which folds it. */
export function SectionHeading({ section, isFolded, isPhone, tabIndex, onToggle, onEnd }: {
  section: ListSection
  /** Opens the question of which of its sessions to end. */
  onEnd?: () => void
  isFolded: boolean
  isPhone: boolean
  tabIndex: number
  onToggle: () => void
}) {
  return (
    <h2 data-row={onEnd ? true : undefined} className={cn(onEnd && 'group/row relative', 'pt-2 font-medium', isPhone ? 'text-[13px]' : 'text-xs', section.key === 'needs you' ? 'text-warning-foreground' : section.key === 'finished' ? 'text-news-text' : 'text-muted-foreground')}>
      <button type="button" data-item={`section ${section.key}`} data-name={section.title} tabIndex={tabIndex} aria-expanded={!isFolded} onClick={onToggle} className={cn('min-tap-44 flex w-full items-center gap-1.5 rounded-lg px-1 py-1 text-left', onEnd && (isPhone ? 'pr-12' : 'pointer-coarse:pr-12'), FOCUS)}>
        <Chevron isOpen={!isFolded} />
        <span className="min-w-0 truncate" title={section.title}>{section.title}</span>
        <span className={cn('ml-auto pr-1.5 tabular-nums', section.key !== 'needs you' && 'text-muted-foreground', onEnd && !isPhone && HIDES)}>{countOf(section)}</span>
      </button>
      {onEnd && (
        <RowMenu name={section.title} isPhone={isPhone} className={isPhone ? 'top-2' : 'top-2 pointer-coarse:top-2'}>
          <GroupMenuItems onEnd={onEnd} />
        </RowMenu>
      )}
    </h2>
  )
}

interface GroupLineProps {
  title: string
  /** Its sessions, for the marks while it is folded. */
  items: ListedSession[]
  isFolded: boolean
  /** The open session is inside, and hidden. */
  open?: string
  isPhone: boolean
  /** Its server, where there are several. */
  server?: ListServer
  /** Absent where nothing can be done, as with a server that is away. */
  actions?: GroupActions
  tabIndex: number
  onToggle: () => void
}

/** Room for the menu button, which covers the end of the line. */
const menuRoom = (isPhone: boolean) => (isPhone ? 'pr-12' : 'pointer-coarse:min-h-11 pointer-coarse:pr-12')
const HIDES = 'pointer-fine:group-hover/row:invisible pointer-fine:group-has-[:focus-visible]/row:invisible pointer-fine:group-has-[[data-state=open]]/row:invisible'

const LineMenu = ({ actions, isPhone }: { actions: GroupActions; isPhone: boolean }) => (
  <RowMenu name={actions.title} isPhone={isPhone} className={isPhone ? 'top-0.5' : 'pointer-coarse:top-0'}>
    <GroupMenuItems {...actions} />
  </RowMenu>
)

const looksOf = ({ items, isFolded, open, isPhone }: GroupLineProps) =>
  lineLook(isPhone, isFolded && items.some((item) => item.ref === open), isFolded && items.some(isBlocked))

/** The line of a group that no session of its own stands for: the whole of it folds. */
export function GroupHeading({ id, ...line }: GroupLineProps & { id: string }) {
  const { title, items, isFolded, server, actions, isPhone, tabIndex, onToggle } = line
  return (
    <div data-row className="group/row relative mb-px">
      <button type="button" data-item={`group ${id}`} data-name={title} tabIndex={tabIndex} aria-expanded={!isFolded} onClick={onToggle} className={cn(looksOf(line), FOCUS, actions && menuRoom(isPhone), actions && !isFolded && 'pointer-fine:group-hover/row:pr-10 pointer-fine:group-has-[:focus-visible]/row:pr-10')}>
        <Chevron isOpen={!isFolded} />
        <span className={cn('min-w-0 truncate font-semibold', !isFolded && 'text-muted-foreground')} title={title}>{title}</span>
        {isFolded && server && <ServerName server={server} className="max-w-[5.25rem] shrink-0" />}
        {isFolded && <Marks items={items} className={actions && !isPhone ? HIDES : undefined} />}
      </button>
      {actions && <LineMenu actions={actions} isPhone={isPhone} />}
    </div>
  )
}

/** The chevron of a group that a session leads. The right arrow of the list's keys leads on past it. */
export function LeadChevron({ name, isFolded, isPhone, onToggle, className }: { name: string; isFolded: boolean; isPhone: boolean; onToggle: () => void; className?: string }) {
  return (
    <button
      type="button"
      data-row-fold={name}
      tabIndex={isPhone ? 0 : -1}
      aria-label={`${isFolded ? 'Expand' : 'Minimize'} ${name}`}
      aria-expanded={!isFolded}
      onClick={onToggle}
      className={cn('z-10 grid h-5 w-5 place-items-center rounded-md text-muted-foreground before:absolute before:content-[""] hover:text-foreground', isPhone ? 'before:-inset-3' : 'before:-inset-1.5', FOCUS, className)}
    >
      <Chevron isOpen={!isFolded} />
    </button>
  )
}

/** A folded group of a session and those it started: one line that leads to that session. */
export function FoldedLead({ lead, ...line }: GroupLineProps & { lead: ListedSession }) {
  const { title, items, open, isPhone, server, actions, tabIndex, onToggle } = line
  const opens = useOpens(!isPhone)
  return (
    <div data-row className={cn(looksOf(line), 'group/row relative mb-px gap-1.5', actions && menuRoom(isPhone))}>
      <LeadChevron name={title} isFolded isPhone={isPhone} onToggle={onToggle} className="relative -ml-1 shrink-0" />
      <Link
        to="/sessions/$sessionId"
        params={{ sessionId: lead.ref }}
        search={lead.wait ? answerView(lead.wait) : {}}
        {...opens(lead.ref === open)}
        data-item={lead.ref}
        data-name={title}
        tabIndex={tabIndex}
        aria-current={lead.ref === open ? 'page' : undefined}
        className={cn('flex min-w-0 flex-1 items-center gap-2 self-stretch rounded-lg', FOCUS)}
      >
        <span className="min-w-0 truncate font-semibold" title={title}>{title}</span>
        {server && <ServerName server={server} className="max-w-[5.25rem] shrink-0" />}
        <Marks items={items} className={actions && !isPhone ? HIDES : undefined} />
      </Link>
      {actions && <LineMenu actions={actions} isPhone={isPhone} />}
    </div>
  )
}
