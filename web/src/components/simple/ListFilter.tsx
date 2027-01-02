import { ChevronDown, ListFilter as FilterIcon, MessageCircleQuestion, Server, ServerOff, X } from 'lucide-react'
import { Fragment } from 'react'
import { ServersAwayNote, TryAgainItem } from '@/components/ServersAway'
import { StateDot } from '@/components/StateDot'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import type { Listed, SessionSource } from '@/hooks/useSessionSource'
import { hiddenWaits, NO_PROJECT, onProject, onServer, waitCount } from '@/lib/sessionOrder'
import { LOOKS } from '@/lib/sessionState'
import { cn } from '@/lib/utils'

const ALL = '*'

/** One way to narrow the list, and a part of the menu. */
export interface FilterPart {
  title: string
  /** What the choice of all of them says, and how many that is, where it says so. */
  all: string
  total?: { count: number; waits: number }
  /** Null for all. */
  value: string | null
  options: { value: string; name: string; count: number; waits?: number; offline?: boolean }[]
  onChoose: (value: string | null) => void
}

export const serverPart = (source: SessionSource, value: string | null, onChoose: FilterPart['onChoose']): FilterPart => ({
  title: 'Server',
  all: 'All servers',
  value,
  onChoose,
  options: source.servers.map(({ key, name, online }) => ({ value: key, name, count: onServer(source, key).sessions.length, waits: waitCount(onServer(source, key)), offline: !online })),
})

export const projectPart = (source: SessionSource, names: string[], value: string | null, onChoose: FilterPart['onChoose']): FilterPart => ({
  title: 'Project',
  all: 'All',
  total: { count: source.sessions.length + source.outside.length, waits: waitCount(source) },
  value,
  onChoose,
  options: [...names, NO_PROJECT].flatMap((key) => {
    const of = onProject(source, key)
    const count = of.sessions.length + of.outside.length
    // "No project" is a choice while something is in it, and stays while it is the chosen one.
    if (key === NO_PROJECT && count === 0 && value !== NO_PROJECT) return []
    return [{ value: key, name: key === NO_PROJECT ? 'No project' : key, count, waits: waitCount(of) }]
  }),
})

/** What the button says: "All sessions", the choice, or one choice "on" the other. */
const labelOf = (parts: FilterPart[]) =>
  parts.flatMap(({ value, options }) => options.find((option) => option.value === value)?.name ?? []).join(' on ') || 'All sessions'

/** ListFilter is one button that says whose sessions the list shows, and opens a menu to choose. */
export function ListFilter({ parts, onClear }: { parts: FilterPart[]; onClear: () => void }) {
  const label = labelOf(parts)
  const isSet = parts.some(({ value }) => value !== null)
  const isOffline = parts.some(({ options }) => options.some(({ offline }) => offline))
  return (
    <div className="flex gap-1">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="sm" aria-label={`Filter: ${label}${isOffline ? ', a server is offline' : ''}`} className={cn('min-tap-44 min-w-0 flex-1 gap-2 bg-background', isSet && 'bg-accent')}>
            <FilterIcon aria-hidden="true" className="h-4 w-4 shrink-0" />
            <span className="min-w-0 flex-1 truncate text-left" title={label}>{label}</span>
            {isOffline && <ServerOff aria-hidden="true" data-offline className="h-4 w-4 shrink-0 text-muted-foreground" />}
            <ChevronDown aria-hidden="true" className="h-4 w-4 shrink-0" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-h-[60vh] w-[var(--radix-dropdown-menu-trigger-width)] overflow-y-auto">
          {parts.map((part) => (
            <Part key={part.title} {...part} />
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {isSet && (
        <Tip label="Show all sessions">
          <Button variant="outline" size="sm" className="min-tap-44 shrink-0 bg-background px-2.5" aria-label="Show all sessions" onClick={onClear}>
            <X aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      )}
    </div>
  )
}

function Part({ title, all, total, value, options, onChoose }: FilterPart) {
  const row = 'min-tap-44 gap-2'
  return (
    <DropdownMenuRadioGroup aria-label={title} value={value ?? ALL} onValueChange={(next) => onChoose(next === ALL ? null : next)} className="border-border [&+&]:mt-1 [&+&]:border-t [&+&]:pt-1">
      <DropdownMenuLabel className="px-2.5 pb-1 pt-1.5 text-xs font-semibold">{title}</DropdownMenuLabel>
      <DropdownMenuRadioItem value={ALL} className={row}>
        <span className="min-w-0 flex-1 truncate">{all}</span>
        {total && <Counts {...total} />}
      </DropdownMenuRadioItem>
      {options.map((option) => (
        <Fragment key={option.value}>
          <DropdownMenuRadioItem value={option.value} className={row}>
            <span className="min-w-0 flex-1 truncate" title={option.name}>{option.name}</span>
            <Counts {...option} />
          </DropdownMenuRadioItem>
          {option.offline && <TryAgainItem of={option.value} className="min-tap-44 pl-5 text-muted-foreground" />}
        </Fragment>
      ))}
    </DropdownMenuRadioGroup>
  )
}

/** How many a choice has, and apart from that how many of them wait: as a folded group says it. */
function Counts({ count, waits, offline }: { count: number; waits?: number; offline?: boolean }) {
  return (
    <span className="flex shrink-0 items-center gap-1.5 text-muted-foreground">
      {offline ? (
        <>
          <ServerOff aria-hidden="true" className="h-3.5 w-3.5" />
          offline
        </>
      ) : (
        <span className="tabular-nums">{count}</span>
      )}
      {waits ? (
        <span className="flex items-center gap-1 text-warning-foreground">
          <StateDot tone={LOOKS.needs_you.tone} label="" />
          <span className="tabular-nums">{waits}</span>
          <span className="sr-only">{waits === 1 ? 'needs' : 'need'} you</span>
        </span>
      ) : null}
    </span>
  )
}

const NOTE = 'flex items-center gap-2 py-1 pl-2.5 pr-1 text-[13px] leading-[1.125rem]'

interface NotesProps {
  source: SessionSource
  /** What the filter leaves of it. */
  shown: Listed
  /** The chosen server, null for all. */
  server: string | null
  onClear: () => void
}

/** What the user would miss otherwise: why the chosen server is away, a wait that the filter hides, and
 *  what is wrong with a server. */
export function FilterNotes({ source, shown, server, onClear }: NotesProps) {
  const hidden = hiddenWaits(source, shown)
  const troubled = source.servers.filter(({ key, online, trouble }) => online && trouble && (server === null || server === key))
  return (
    <>
      {server !== null && <ServersAwayNote of={server} />}
      {hidden > 0 && (
        <Alert variant="warning" size="compact" role="note" className={NOTE}>
          <MessageCircleQuestion aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 truncate">
            {hidden} more {hidden === 1 ? 'needs' : 'need'} you
          </span>
          <Button variant="ghost" size="sm" className="min-tap-44 h-7 shrink-0 px-2 text-[13px] text-inherit" onClick={onClear}>
            Show all
          </Button>
        </Alert>
      )}
      {troubled.map(({ key, trouble }) => (
        <Alert key={key} variant="warning" size="compact" role="note" className={cn(NOTE, 'min-h-9')}>
          <Server aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="line-clamp-3 min-w-0 flex-1 break-words" title={trouble}>
            {trouble}
          </span>
        </Alert>
      ))}
    </>
  )
}
