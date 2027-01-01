import { ServerOff } from 'lucide-react'
import { useState } from 'react'
import type { ServerStatus } from '@/api/servers'
import { serverTrouble } from '@/components/ServerLabel'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

/** More than this many have one line together until a click unfolds them. */
const EACH = 2

/** Those that cannot be reached, also while one of them is tried again. One that was never there is
 *  none before the first attempt has ended. */
export const awayServers = (servers: ServerStatus[] = []) =>
  servers.filter(({ state, seen_at: seen, problem }) => state === 'offline' || state === 'attention' || (state === 'connecting' && Boolean(seen || problem)))

/** ServersAway says, on every page and in both views, which servers cannot be reached and why, and tries
 *  again when asked. */
export function ServersAway({ className }: { className?: string }) {
  const { servers, retryServer } = useShell()
  const [isOpen, setIsOpen] = useState(false)
  const away = awayServers(servers)
  const names = away.map(({ name }) => name).join(', ')
  const failed = away.filter(({ state }) => state !== 'connecting').map(({ name }) => name).join(', ')
  const isFolded = away.length > EACH && !isOpen
  return (
    <>
      {/* Always there, so that a screen reader hears of the change, and only of that. */}
      <p role="status" className="sr-only">
        {failed && `Cannot be reached: ${failed}`}
      </p>
      {away.length > 0 && (
        <section
          aria-label="Servers that are away"
          data-servers-away
          className={cn('relative z-10 shrink-0 border-y border-border bg-muted px-3 text-[13px] leading-[1.125rem] text-muted-foreground md:px-6', className)}
        >
          {away.length > EACH && (
            <button type="button" aria-expanded={isOpen} onClick={() => setIsOpen(!isOpen)} className="min-tap-44 flex min-h-9 w-full items-center gap-2 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring">
              <ServerOff aria-hidden="true" className="h-4 w-4 shrink-0" />
              <span className="min-w-0 flex-1 truncate">
                {away.length} servers are away: {names}
              </span>
              <span className="shrink-0 text-foreground">{isOpen ? 'Less' : 'Why'}</span>
            </button>
          )}
          {!isFolded && <Rows servers={away} onRetry={retryServer} />}
        </section>
      )}
    </>
  )
}

/** The same over a terminal, whose size it must not change. Only the server of that terminal is there in
 *  full. The others are a word in the corner until a click, since they can be away all day. */
export function ServersAwayOver({ of }: { of: string }) {
  const { servers, retryServer } = useShell()
  const [isOpen, setIsOpen] = useState(false)
  const away = awayServers(servers)
  if (away.length === 0) return null
  const others = away.filter(({ key }) => key !== of)
  const shown = isOpen ? away : away.filter(({ key }) => key === of)
  return (
    <section aria-label="Servers that are away" data-servers-away className="flex flex-col items-end gap-1 p-2 text-[13px] leading-[1.125rem] text-muted-foreground">
      {shown.length > 0 && (
        <div className="pointer-events-auto max-w-[min(36rem,100%)] rounded-md border border-border bg-muted px-3 shadow-lg">
          <Rows servers={shown} onRetry={retryServer} />
        </div>
      )}
      {others.length > 0 && (
        <button type="button" aria-expanded={isOpen} onClick={() => setIsOpen(!isOpen)} className="min-tap-44 pointer-events-auto flex max-w-[60%] items-center gap-1.5 rounded-full border border-border bg-muted px-2.5 py-0.5 text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring">
          <ServerOff aria-hidden="true" className="h-3 w-3 shrink-0" />
          <span className="truncate">{isOpen ? 'Less' : others.length === 1 ? `${others[0].name} is away` : `${others.length} servers are away`}</span>
        </button>
      )}
    </section>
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
