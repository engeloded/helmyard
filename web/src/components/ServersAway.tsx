import { ServerOff } from 'lucide-react'
import { useRef, useState } from 'react'
import type { ServerStatus } from '@/api/servers'
import { serverTrouble } from '@/components/ServerLabel'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

const isAway = ({ state }: ServerStatus) => state === 'offline' || state === 'attention'

/** ServersAway says, on every page and in both views, which servers cannot be reached and why, and tries
 *  again when asked. One line for all of them, which a click unfolds. */
export function ServersAway({ className }: { className?: string }) {
  const { servers = [], retryServer } = useShell()
  const [isOpen, setIsOpen] = useState(false)
  // One that is being tried again stays, so that the line does not come and go.
  const shown = useRef<ReadonlySet<string>>(new Set())
  const away = servers.filter((server) => isAway(server) || (server.state === 'connecting' && shown.current.has(server.key)))
  shown.current = new Set(away.map(({ key }) => key))
  if (away.length === 0) return null
  const [first] = away
  const isOne = away.length === 1
  const retry = (server: ServerStatus, name: string) => (
    <Button variant="ghost" size="sm" className="min-tap-44 h-7 shrink-0 px-2 text-[13px] text-inherit" aria-label={name} disabled={server.state === 'connecting'} onClick={() => retryServer?.(server.key)}>
      {server.state === 'connecting' ? 'Trying…' : 'Try again'}
    </Button>
  )
  return (
    <section aria-label="Servers that are away" className={cn('relative z-10 shrink-0 border-y border-border bg-muted px-3 text-[13px] leading-[1.125rem] text-muted-foreground md:px-6', className)}>
      <div className="flex min-h-9 items-center gap-2">
        <ServerOff aria-hidden="true" className="h-4 w-4 shrink-0" />
        <button type="button" aria-expanded={isOpen} onClick={() => setIsOpen(!isOpen)} className="min-tap-44 min-w-0 flex-1 py-1 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring">
          <span role="status" className={cn('block break-words', !(isOpen && isOne) && 'line-clamp-2 md:line-clamp-1')}>
            {isOne ? serverTrouble(first) : `${away.length} servers are away: ${away.map(({ name }) => name).join(', ')}`}
          </span>
        </button>
        {isOne && retry(first, `Try ${first.name} again`)}
      </div>
      {isOpen && !isOne && (
        <ul className="max-h-[40dvh] space-y-1 overflow-y-auto pb-2 pl-6">
          {away.map((server) => (
            <li key={server.key} className="flex items-center gap-2">
              <span className="min-w-0 flex-1 break-words">{serverTrouble(server)}</span>
              {retry(server, `Try ${server.name} again`)}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
