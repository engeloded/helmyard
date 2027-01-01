import { X } from 'lucide-react'
import type { PullChecks } from '@/api/types'
import { webUrl } from '@/lib/serverRef'
import { cn } from '@/lib/utils'

export function PullFailures({ checks }: { checks: PullChecks }) {
  if (!checks.failures?.length) return null
  const more = checks.failed - checks.failures.length
  return (
    <ul aria-label="Failed checks" className="mt-2 flex flex-wrap gap-1.5">
      {checks.failures.map((check, i) => (
        <li key={`${check.name} ${i}`} className="min-w-0 max-w-full">
          <FailedCheck name={check.name} url={webUrl(check.url)} />
        </li>
      ))}
      {more > 0 && <li className="self-center px-1 text-xs text-muted-foreground">and {more} more</li>}
    </ul>
  )
}

const CHIP = 'relative z-10 inline-flex min-h-7 min-tap-44 max-w-full items-center gap-1.5 rounded-full border border-destructive-border bg-destructive-soft px-3 text-xs font-medium text-destructive-text'

function FailedCheck({ name, url }: { name: string; url?: string }) {
  const body = (
    <>
      <X aria-hidden="true" className="h-3 w-3 shrink-0" />
      <span className="min-w-0 truncate">{name}</span>
    </>
  )
  if (!url) return <span className={CHIP}>{body}</span>
  return (
    <a href={url} target="_blank" rel="noopener noreferrer" className={cn(CHIP, 'outline-none hover:border-destructive focus-visible:ring-2 focus-visible:ring-ring')}>
      {body}
    </a>
  )
}
