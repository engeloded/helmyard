import { cn } from '@/lib/utils'

export type DotTone = 'live' | 'waiting' | 'finished' | 'idle' | 'quiet' | 'ended' | 'away'

// Each has a shape of its own, so that colour is never all that tells them apart.
const TONES: Record<DotTone, string> = {
  waiting: 'h-2 w-2 rotate-45 rounded-[1.5px] bg-signal glow-waiting',
  finished: 'h-2 w-2 rounded-[2px] bg-news',
  live: 'h-[9px] w-[9px] rounded-full bg-glow glow-live',
  idle: 'h-[9px] w-[9px] rounded-full border-2 border-muted-foreground',
  quiet: 'h-[9px] w-[9px] rounded-full border-2 border-glow bg-[linear-gradient(90deg,hsl(var(--glow))_50%,transparent_50%)]',
  ended: 'h-[2px] w-[9px] rounded-full bg-muted-foreground',
  away: 'h-[9px] w-[9px] rounded-full border border-dashed border-muted-foreground',
}

/** StateDot is the state of a session at a glance. `label` says it in words. */
export function StateDot({ tone, label, className }: { tone: DotTone; label: string; className?: string }) {
  return (
    <span data-state-dot className={cn('inline-flex shrink-0 items-center', className)} title={label}>
      {/* A box of one size, so that no row moves when the shape changes. */}
      <span className="grid h-[9px] w-[9px] place-items-center">
        <span aria-hidden="true" className={TONES[tone]} />
      </span>
      <span className="sr-only">{label}</span>
    </span>
  )
}
