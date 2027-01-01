import type { QuotaWindow } from '@/api/types'
import { quotaParts } from '@/lib/quota'

/** QuotaUsed says how much of its usage limits Codex last wrote is used, nothing without that.
 *  `short` is for a narrow place: the fullest window alone. */
export function QuotaUsed({ quota, short, className }: { quota?: QuotaWindow[]; short?: boolean; className?: string }) {
  const parts = quotaParts(quota, new Date(), short)
  if (parts.length === 0) return null
  return (
    <span data-quota className={className} title="As Codex last wrote it in this session">
      <span className={short ? 'sr-only' : undefined}>Codex used: </span>
      {parts.join(' · ')}
    </span>
  )
}
