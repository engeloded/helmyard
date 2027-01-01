import { Link } from '@tanstack/react-router'
import { ArrowUpRight } from 'lucide-react'
import type { Snapshot } from '@/api/types'
import { countWords } from '@/lib/pulls'
import { cn } from '@/lib/utils'

const COLORS = { failed: 'font-semibold text-destructive-text', ready: 'font-semibold text-success', running: 'text-foreground', review: 'text-foreground' }

/** One line on the home page that leads to the pull requests: nothing while there is nothing to say. */
export function PullsLine({ counts }: { counts: Snapshot['pulls'] }) {
  const words = counts ? countWords(counts) : []
  if (words.length === 0) return null
  return (
    <Link
      to="/pulls"
      aria-label={`Pull requests: ${words.map(({ text }) => text).join(' · ')}`}
      className="flex min-h-11 min-tap-44 flex-wrap items-center gap-x-2 gap-y-0.5 rounded-[0.875rem] px-3.5 py-2.5 text-sm outline-none hover:bg-foreground/[0.03] focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
    >
      <span>Pull requests<span className="sr-only">: </span></span>
      <span className="ml-auto text-xs">
        {words.map(({ key, text }, i) => (
          <span key={key}>
            {i > 0 && <span className="text-muted-foreground"> · </span>}
            <span className={cn('whitespace-nowrap', COLORS[key])}>{text}</span>
          </span>
        ))}
      </span>
      <ArrowUpRight aria-hidden="true" className="h-4 w-4 shrink-0 text-primary" />
    </Link>
  )
}
