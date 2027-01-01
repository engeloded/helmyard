// The message that the visible text belongs to, with the ways to the one before and after. It
// stands around the terminal: at the start of the bar on a computer, over it on a phone.

import { ChevronDown, ChevronUp } from 'lucide-react'
import { Tip } from '@/components/ui/tip'
import { useLabel } from '@/lib/keys/store'
import { cn } from '@/lib/utils'
import type { Jump } from './useJump'

export function JumpBar({ jump, isPhone }: { jump: Jump; isPhone?: boolean }) {
  const labelled = useLabel()
  const button = (direction: -1 | 1, label: string, command: 'previous message' | 'next message', isOn: boolean) => (
    <Tip label={isPhone ? undefined : labelled(label, command)}>
      <button
        type="button"
        aria-label={label}
        disabled={!isOn}
        onMouseDown={(event) => event.preventDefault()}
        onClick={() => jump.go(direction)}
        className={cn(
          'inline-flex h-8 min-w-8 shrink-0 items-center justify-center rounded-full text-muted-foreground transition hover:bg-accent hover:text-accent-foreground disabled:pointer-events-none disabled:opacity-40',
          isPhone && 'min-tap-44 h-9 min-w-11',
        )}
      >
        {direction < 0 ? <ChevronUp className="h-4 w-4" /> : <ChevronDown className="h-4 w-4" />}
      </button>
    </Tip>
  )
  return (
    <div data-jump className={cn('flex min-w-0 flex-1 items-center gap-0.5', isPhone && 'h-9 shrink-0 flex-none px-2')}>
      <div className="min-w-0 flex-1">
        {jump.text ? (
          <button
            type="button"
            aria-label="Go to this message"
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => jump.go(0)}
            className="flex h-8 max-w-full items-center gap-1.5 rounded-full px-1.5 text-xs text-foreground hover:bg-accent"
          >
            <span aria-hidden="true" className="font-mono text-primary">❯</span>
            <span className="truncate" dir="auto">{jump.text.trim().split('\n')[0]}</span>
          </button>
        ) : null}
      </div>
      {button(-1, 'Previous message', 'previous message', jump.canUp)}
      {button(1, 'Next message', 'next message', jump.canDown)}
    </div>
  )
}
