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
 *  again when asked. Above a page it takes its place. `floating` lies over a terminal, whose size it must
 *  not change. */
export function ServersAway({ floating, className }: { floating?: boolean; className?: string }) {
  const { servers, retryServer } = useShell()
  const [isOpen, setIsOpen] = useState(false)
  const away = awayServers(servers)
  const names = away.map(({ name }) => name).join(', ')
  const isFolded = away.length > EACH && !isOpen
  return (
    <>
      {/* Always there, so that a screen reader hears of the change, and only of that. */}
      {!floating && (
        <p role="status" className="sr-only">
          {names && `Cannot be reached: ${names}`}
        </p>
      )}
      {away.length > 0 && (
        <section
          aria-label="Servers that are away"
          data-servers-away
          className={cn(
            'z-10 bg-muted text-[13px] leading-[1.125rem] text-muted-foreground',
            floating ? 'pointer-events-auto m-2 ml-auto w-fit max-w-[min(36rem,calc(100%-1rem))] rounded-md border border-border px-3 shadow-lg' : 'relative shrink-0 border-y border-border px-3 md:px-6',
            className,
          )}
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
          {!isFolded && (
            <ul className="max-h-[40dvh] overflow-y-auto">
              {away.map((server) => (
                <Away key={server.key} server={server} onRetry={() => retryServer?.(server.key)} />
              ))}
            </ul>
          )}
        </section>
      )}
    </>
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
