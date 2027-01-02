// What SessionBay lays on the own view's pane: the user's messages as marks on the scrollbar, and
// the way back to the end for someone who reads further up. Neither takes room from the terminal.

import { ArrowDown } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Reading } from './newLines'

/** Beside the hits of a search. */
export function MessageTicks({ at }: { at: number[] }) {
  if (at.length === 0) return null
  return (
    <div aria-hidden="true" data-message-ticks className="pointer-events-none absolute inset-y-0 right-0 w-2.5">
      {at.map((place) => (
        <i key={place} className="absolute right-0 h-[3px] w-1.5 rounded-full bg-[var(--term-cursor)]" style={{ top: `${place * 100}%` }} />
      ))}
    </div>
  )
}

export function NewLines({ reading, onEnd }: { reading: Reading; onEnd: () => void }) {
  if (!reading.isUp) return null
  return (
    <Button
      type="button"
      size="sm"
      data-new-lines
      onMouseDown={(event) => event.preventDefault()}
      onClick={onEnd}
      className="absolute bottom-3 right-6 z-10 h-8 gap-1.5 text-xs shadow-lg hover:bg-primary"
    >
      {reading.newLines > 0 ? `${reading.newLines.toLocaleString('en-US')} new ${reading.newLines === 1 ? 'line' : 'lines'}` : 'Latest'}
      <ArrowDown className="h-3.5 w-3.5" />
    </Button>
  )
}
