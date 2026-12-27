import { useEffect, useRef, useState } from 'react'
import type { ChatContextSize } from '@/api/types'
import { useBackLayer } from '@/lib/backLayers'
import { cn } from '@/lib/utils'

/** From this part of the limit on, the agent is about to sum the conversation up. */
const NEAR = 0.85
const RADIUS = 5
const AROUND = 2 * Math.PI * RADIUS

const short = (tokens: number) => (tokens < 999_500 ? `${Math.max(1, Math.round(tokens / 1000))}K` : `${(tokens / 1_000_000).toFixed(1).replace('.0', '')}M`)
const exact = (tokens: number) => tokens.toLocaleString('en-US')

export function contextWords({ tokens, limit, compacts }: ChatContextSize): string {
  if (limit === 0) return `${exact(tokens)} tokens in the conversation.`
  const size = `${exact(tokens)} of ${exact(limit)} tokens.`
  return compacts ? `${size} The agent sums up the conversation at about ${exact(limit)}.` : `${size} The agent does not sum up the conversation by itself.`
}

/** How much of it has room: all, only the ring, or only the ring while the screen is low. */
export type ContextRoom = 'all' | 'ring' | 'ring-when-low'

/** ChatContext shows how full the conversation is, beside Send. A tap says it in words. */
export function ChatContext({ context, room = 'all' }: { context: ChatContextSize; room?: ContextRoom }) {
  const { tokens, limit } = context
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const near = limit > 0 && tokens >= limit * NEAR
  const words = contextWords(context)
  useBackLayer(open, () => setOpen(false))

  useEffect(() => {
    if (!open) return
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !root.current?.contains(e.target as Node)) setOpen(false)
    }
    window.addEventListener('pointerdown', close)
    window.addEventListener('keydown', close)
    return () => {
      window.removeEventListener('pointerdown', close)
      window.removeEventListener('keydown', close)
    }
  }, [open])

  return (
    <div ref={root}>
      <button
        type="button"
        data-chat-context={near ? 'near' : 'calm'}
        aria-label={`Context: ${words}`}
        aria-expanded={open}
        title={words}
        // The keyboard of a phone stays open.
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setOpen(!open)}
        className={cn(
          'min-tap-44 flex h-9 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md px-1.5 text-xs leading-none tabular-nums focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          // As wide as the other buttons it would leave no room for the first word.
          room === 'ring' && 'min-w-0!',
          near ? 'font-medium text-warning-foreground' : 'text-muted-foreground hover:text-foreground',
        )}
      >
        {limit > 0 && (
          <svg viewBox="0 0 14 14" className="h-4 w-4 shrink-0 -rotate-90" aria-hidden="true" fill="none" strokeWidth="2.5" stroke="currentColor">
            <circle cx="7" cy="7" r={RADIUS} className="opacity-25" />
            <circle cx="7" cy="7" r={RADIUS} strokeDasharray={`${(tokens / limit) * AROUND} ${AROUND}`} />
          </svg>
        )}
        {limit > 0 ? (
          <span className={cn(room === 'ring' && 'sr-only', room === 'ring-when-low' && '[@container_(max-height:240px)]:sr-only')}>
            {short(tokens)}
            {/* Beside three buttons the narrowest phones have no room for it. */}
            <span className={cn(room === 'ring-when-low' && 'max-[389px]:sr-only')}>{` / ${short(limit)}`}</span>
          </span>
        ) : short(tokens)}
      </button>
      {open && (
        <p role="status" className="absolute bottom-full right-3 z-[5] mb-2 w-max max-w-[min(18rem,80vw)] rounded-md border border-border bg-popover px-3 py-2 text-[13px] text-popover-foreground shadow-md">
          {words}
        </p>
      )}
    </div>
  )
}
