import type { LiveSession } from '@/api/types'
import { sessionLabel } from '@/lib/sessionName'
import { cn } from '@/lib/utils'

/** The lists indent two levels below a lead. A session that is deeper says how deep it is. */
export const DEEPEST_INDENT = 2

/** The names on the way down to a session, and that of the one that started it. The way has only
 *  live ones, so the one that started it is not always the last above. */
export function lineage(session: LiveSession, starters: LiveSession[]) {
  const by = starters[0]?.id === session.parent_id ? starters[0] : undefined
  return { path: [...starters].reverse().concat(session).map(sessionLabel), by: by && sessionLabel(by) }
}

/** The level in words. `by` is the session that started it, absent where that one is not known. */
export const levelWords = (depth: number, by?: string) => (by ? `level ${depth}, started by ${by}` : `level ${depth}`)

/** DepthMark says the level of a session that stands deeper than it is indented, and on hover the
 *  whole way to it. `path` has the names from the top, its own last. */
export function DepthMark({ depth, path, by, className }: { depth: number; path: string[]; by?: string; className?: string }) {
  if (depth <= DEEPEST_INDENT) return null
  return (
    <span data-depth={depth} className={cn('shrink-0 text-xs font-normal tabular-nums text-muted-foreground', className)} title={path.join(' › ')}>
      <span aria-hidden="true">↳{depth}</span>
      <span className="sr-only">{levelWords(depth, by)}, </span>
    </span>
  )
}
