import { StateDot } from '@/components/StateDot'
import type { ListServer, OutsideWait } from '@/hooks/useSessionSource'
import { formatElapsed } from '@/lib/relativeTime'
import { LOOKS } from '@/lib/sessionState'
import { cn } from '@/lib/utils'
import { AMBER, rowLook } from './ListRow'
import { ServerName } from './ServerName'

/** A wait of an agent that the app did not start. There is no page to open, so it says where it is. */
export function OutsideRow({ wait, from, isPhone, isAmber }: OutsideWait & { from?: ListServer; isPhone: boolean; isAmber: boolean }) {
  return (
    <div className={cn(rowLook(isPhone), 'mb-px', isAmber && AMBER)} title={`${wait.message}\n${wait.cwd}`}>
      <StateDot {...LOOKS[isAmber ? 'needs_you' : 'finished']} className="h-5" />
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-sm font-medium leading-5">{wait.name}</span>
          <span className="shrink-0 text-xs tabular-nums text-muted-foreground">{formatElapsed(wait.since)}</span>
        </p>
        <p className="truncate text-[13px] leading-5">{wait.message}</p>
        <p className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground">{wait.cwd}</span>
          {from && <ServerName server={from} className="max-w-[5.25rem] shrink-0" />}
        </p>
      </div>
    </div>
  )
}
