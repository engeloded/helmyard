import { Wifi, WifiOff } from 'lucide-react'
import { cn } from '@/lib/utils'
import type { DaemonStatus } from '../hooks/useDaemonLiveness'
import { Tip } from '@/components/ui/tip'

const LOOK = {
  up: { text: 'daemon up', className: 'text-success' },
  checking: { text: 'checking the daemon', className: 'text-muted-foreground animate-pulse' },
  down: { text: 'daemon down', className: 'text-destructive-text' },
} as const satisfies Record<DaemonStatus, unknown>

/** The state of the daemon in words. `polling`: the live feed is lost, and the page asks now and then. */
export const daemonWords = (status: DaemonStatus, polling = false) => (status === 'up' && polling ? 'daemon up, live updates lost: polling' : LOOK[status].text)

/** DaemonBadge is one small icon for the state of the daemon. It says it in words to a pointer that
 *  rests on it and to a screen reader. */
export function DaemonBadge({ status }: { status: DaemonStatus }) {
  const Icon = status === 'down' ? WifiOff : Wifi
  const { text, className } = LOOK[status]
  return (
    <Tip label={text}>
      <span className={cn('inline-flex shrink-0', className)}>
        <Icon className="h-3.5 w-3.5" aria-hidden="true" />
        <span className="sr-only">{text}</span>
      </span>
    </Tip>
  )
}
