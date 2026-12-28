import { Link } from '@tanstack/react-router'
import { ChevronRight, GitPullRequest } from 'lucide-react'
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
      className="glass flex min-h-11 min-tap-44 items-center gap-3 rounded-[1.375rem] px-4 py-2.5 text-sm outline-none hover:bg-foreground/[0.03] focus-visible:ring-2 focus-visible:ring-ring"
    >
      <GitPullRequest aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="text-muted-foreground">Pull requests: </span>
        {words.map(({ key, text }, i) => (
          <span key={key}>
            {i > 0 && <span className="text-muted-foreground"> · </span>}
            <span className={cn('whitespace-nowrap', COLORS[key])}>{text}</span>
          </span>
        ))}
      </span>
      <ChevronRight aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
    </Link>
  )
}
