import { ServerOff } from 'lucide-react'
import { useState } from 'react'
import type { ServerStatus } from '@/api/servers'
import { serverTrouble } from '@/components/ServerLabel'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

/** Those that cannot be reached, also while one of them is tried again. One that was never there is
 *  none before the first attempt has ended. */
export const awayServers = (servers: ServerStatus[] = []) =>
  servers.filter(({ state, seen_at: seen, problem }) => state === 'offline' || state === 'attention' || (state === 'connecting' && Boolean(seen || problem)))

/** ServersAwayStatus tells a screen reader which servers cannot be reached. */
export function ServersAwayStatus() {
  const { servers } = useShell()
  const failed = awayServers(servers).filter(({ state }) => state !== 'connecting').map(({ name }) => name).join(', ')
  // Always there, so that a screen reader hears of the change, and only of that.
  return (
    <p role="status" className="sr-only">
      {failed && `Cannot be reached: ${failed}`}
    </p>
  )
}

/** ServersAwayNote says why a server cannot be reached and tries again when asked: the one named, or each
 *  that is away for null. It stands where the server is in question, not over every page. */
export function ServersAwayNote({ of, className }: { of: string | null; className?: string }) {
  const { servers, retryServer } = useShell()
  const away = awayServers(servers).filter(({ key }) => of === null || key === of)
  if (away.length === 0) return null
  // A server that does not answer is only to be known. One that cannot go on without the user warns.
  const variant = away.some(({ state }) => state === 'attention') ? 'warning' : 'muted'
  return (
    <Alert role="region" aria-label="Servers that are away" data-servers-away variant={variant} size="compact" className={cn('shrink-0 py-0 pl-2.5 pr-1 text-[13px] leading-[1.125rem]', className)}>
      <Rows servers={away} onRetry={retryServer} />
    </Alert>
  )
}

interface SessionServerNoteProps {
  /** The server of the session, none for this one. */
  server?: ServerStatus
  /** The terminal has the note lying over it (ServersAwayOver): here it would resize the agent. */
  isOverTerminal: boolean
  isFlush: boolean
}

/** What the page of a session says about its server. */
export function SessionServerNote({ server, isOverTerminal, isFlush }: SessionServerNoteProps) {
  if (!server) return null
  const trouble = server.state === 'online' && serverTrouble(server)
  if (trouble) return <Alert variant="warning" size="compact" role="status" className="shrink-0 rounded-none border-x-0 border-t-0 py-1.5 text-xs">{trouble}</Alert>
  return isOverTerminal ? null : <ServersAwayNote of={server.key} className={isFlush ? 'rounded-none border-x-0 border-t-0 px-3' : undefined} />
}

/** The same over a terminal, whose size it must not change. */
export function ServersAwayOver({ of }: { of: string }) {
  return <ServersAwayNote of={of} className="pointer-events-auto m-2 ml-auto max-w-[min(36rem,100%)] shadow-lg" />
}

/** Tries a server that is away again, from a menu, which stays open to show what comes of it. */
export function TryAgainItem({ of, className }: { of: string; className?: string }) {
  const { servers, retryServer } = useShell()
  const server = awayServers(servers).find(({ key }) => key === of)
  if (!server) return null
  const isTrying = server.state === 'connecting'
  return (
    <DropdownMenuItem
      className={cn(isTrying && 'opacity-50', className)}
      aria-label={isTrying ? `Trying ${server.name}…` : `Try ${server.name} again`}
      // Not disabled, which would take the focus of the keyboard.
      aria-disabled={isTrying || undefined}
      onSelect={(event) => {
        event.preventDefault()
        if (!isTrying) retryServer?.(server.key)
      }}
    >
      {isTrying ? 'Trying…' : 'Try again'}
    </DropdownMenuItem>
  )
}

function Rows({ servers, onRetry }: { servers: ServerStatus[]; onRetry?: (key: string) => void }) {
  return (
    <ul className="max-h-[40dvh] overflow-y-auto">
      {servers.map((server) => (
        <Away key={server.key} server={server} onRetry={() => onRetry?.(server.key)} />
      ))}
    </ul>
  )
}

function Away({ server, onRetry }: { server: ServerStatus; onRetry: () => void }) {
  const [isWhole, setIsWhole] = useState(false)
  const isTrying = server.state === 'connecting'
  return (
    <li className="flex min-h-9 items-center gap-2">
      <ServerOff aria-hidden="true" className="h-4 w-4 shrink-0" />
      <button type="button" aria-expanded={isWhole} onClick={() => setIsWhole(!isWhole)} className={cn('min-tap-44 min-w-0 flex-1 break-words py-1 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring')}>
        <span className={cn(!isWhole && 'line-clamp-2')}>{serverTrouble(server)}</span>
      </button>
      <Button variant="ghost" size="sm" className="min-tap-44 h-7 shrink-0 px-2 text-[13px] text-inherit" aria-label={`Try ${server.name} again`} disabled={isTrying} onClick={onRetry}>
        {isTrying ? 'Trying…' : 'Try again'}
      </Button>
    </li>
  )
}
