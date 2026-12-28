import { ChevronDown, MessageCircleQuestion, Server, ServerOff } from 'lucide-react'
import type { ReactNode } from 'react'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Segmented } from '@/components/ui/segmented'
import type { ListServer, SessionSource } from '@/hooks/useSessionSource'
import { hiddenWaits, onServer, waitsOn } from '@/lib/sessionOrder'
import { cn } from '@/lib/utils'

/** From here on the servers do not fit side by side. */
const MENU_FROM = 4
const ALL = '*'

interface ServerFilterProps {
  source: SessionSource
  filter: string | null
  onFilter: (server: string | null) => void
}

/** ServerFilter shows the sessions of one server or of all. With one server there is nothing to choose. */
export function ServerFilter({ source, filter, onFilter }: ServerFilterProps) {
  const { servers } = source
  if (servers.length < 2) return null
  const choose = (value: string) => onFilter(value === ALL ? null : value)
  return servers.length < MENU_FROM ? (
    <Segmented
      aria-label="Server"
      value={filter ?? ALL}
      onChange={choose}
      options={[{ value: ALL, label: 'All' }, ...servers.map((server) => ({ value: server.key, label: <Name server={server} waits={waitsOn(source, server.key)} /> }))]}
    />
  ) : (
    <ServerPick source={source} filter={filter} onChoose={choose} />
  )
}

function Name({ server, waits }: { server: ListServer; waits: boolean }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5" title={server.online ? server.name : `${server.name}, offline`}>
      {!server.online && <ServerOff aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />}
      <span className="truncate">{server.name}</span>
      {waits && <StateDot tone="waiting" label="something waits" />}
    </span>
  )
}

function ServerPick({ source, filter, onChoose }: { source: SessionSource; filter: string | null; onChoose: (value: string) => void }) {
  const { servers, sessions } = source
  const chosen = servers.find((server) => server.key === filter)
  const count = (key: string | null) => onServer(source, key).sessions.length
  const row = (key: string, Icon: typeof Server, name: string, aside: ReactNode, isOn: boolean) => (
    <DropdownMenuItem key={key} aria-current={isOn || undefined} className={cn('min-tap-44 gap-2', isOn && 'bg-accent')} onSelect={() => onChoose(key)}>
      <Icon aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1 truncate" title={name}>
        {name}
      </span>
      {aside}
    </DropdownMenuItem>
  )
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm" className="w-full gap-2 bg-background">
          <Server aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 truncate text-left">{chosen?.name ?? 'All servers'}</span>
          <span className="font-normal tabular-nums text-muted-foreground">{count(filter)}</span>
          <ChevronDown aria-hidden="true" className="h-4 w-4 shrink-0" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-[60vh] w-[var(--radix-dropdown-menu-trigger-width)] overflow-y-auto">
        {row(ALL, Server, 'All servers', <span className="tabular-nums text-muted-foreground">{sessions.length}</span>, filter === null)}
        {servers.map((server) =>
          row(
            server.key,
            server.online ? Server : ServerOff,
            server.name,
            <span className="flex items-center gap-2 text-muted-foreground">
              {waitsOn(source, server.key) && <StateDot tone="waiting" label="something waits" />}
              {server.online ? <span className="tabular-nums">{count(server.key)}</span> : 'offline'}
            </span>,
            filter === server.key,
          ),
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

const NOTE = 'flex items-center gap-2 rounded-xl py-1 pl-2.5 pr-1 text-[13px] leading-[1.125rem]'

/** What the user would miss otherwise: a wait that the filter hides, and a server that is away. */
export function ServerNotes({ source, filter, onFilter }: ServerFilterProps) {
  const { servers, retry } = source
  if (servers.length < 2) return null
  const hidden = hiddenWaits(source, filter)
  const nameOf = (key: string) => servers.find((server) => server.key === key)?.name ?? key
  const troubled = servers.filter((server) => (!server.online || server.trouble) && (filter === null || filter === server.key))
  const act = (label: string, name: string, onClick: () => void) => (
    <Button variant="ghost" size="sm" className="h-7 shrink-0 px-2 text-[13px] text-inherit" aria-label={name} onClick={onClick}>
      {label}
    </Button>
  )
  return (
    <>
      {hidden.count > 0 && (
        <p className={cn(NOTE, 'bg-warning-soft text-warning-foreground shadow-[inset_0_0_0_1px_hsl(var(--warning-border)/0.75)]')}>
          <MessageCircleQuestion aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 truncate">
            {hidden.count} more on {hidden.servers.length === 1 ? nameOf(hidden.servers[0]) : `${hidden.servers.length} servers`}
          </span>
          {act('Show', 'Show all servers', () => onFilter(null))}
        </p>
      )}
      {troubled.map((server) => (
        <p key={server.key} className={cn(NOTE, 'min-h-9 bg-muted text-muted-foreground')}>
          {server.online ? <Server aria-hidden="true" className="h-4 w-4 shrink-0" /> : <ServerOff aria-hidden="true" className="h-4 w-4 shrink-0" />}
          <span className="line-clamp-3 min-w-0 flex-1 break-words" title={server.trouble}>
            {server.trouble ?? `${server.name} can’t be reached`}
          </span>
          {retry && !server.online && act('Try again', `Try ${server.name} again`, () => retry(server.key))}
        </p>
      ))}
    </>
  )
}
