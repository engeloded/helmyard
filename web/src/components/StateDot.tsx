import { cn } from '@/lib/utils'

export type DotTone = 'live' | 'waiting' | 'quiet' | 'ended' | 'away'

const TONES: Record<DotTone, string> = {
  live: 'bg-glow glow-live',
  waiting: 'bg-signal glow-waiting',
  quiet: 'border-2 border-glow',
  ended: 'border border-muted-foreground',
  away: 'border border-dashed border-muted-foreground',
}

/** StateDot is the state of a session at a glance. `label` says it in words. */
export function StateDot({ tone, label, className }: { tone: DotTone; label: string; className?: string }) {
  return (
    <span className={cn('inline-flex shrink-0 items-center', className)} title={label}>
      <span aria-hidden="true" className={cn('h-[9px] w-[9px] rounded-full', TONES[tone])} />
      <span className="sr-only">{label}</span>
    </span>
  )
}
