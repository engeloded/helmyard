import { cn } from '@/lib/utils'

/** The lists indent two levels below a lead. A session that is deeper says how deep it is. */
export const DEEPEST_INDENT = 2

/** DepthMark says the level of a session that stands deeper than it is indented, and on hover the
 *  whole way to it. `path` has the names from the top, its own last. */
export function DepthMark({ depth, path, className }: { depth: number; path: string[]; className?: string }) {
  if (depth <= DEEPEST_INDENT) return null
  return (
    <span data-depth={depth} className={cn('shrink-0 text-xs font-normal tabular-nums text-muted-foreground', className)} title={path.join(' › ')}>
      <span aria-hidden="true">↳{depth}</span>
      <span className="sr-only">level {depth}, started by {path.at(-2)}, </span>
    </span>
  )
}
