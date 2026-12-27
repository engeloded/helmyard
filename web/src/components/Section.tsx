import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

/** A part of a page under its name, with what belongs beside the name at the end of the line. */
export function Section({ title, aside, className, children }: { title: string; aside?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <section aria-label={title} className={cn('min-w-0', className)}>
      <div className="mb-1.5 flex min-h-8 items-center gap-3 px-1.5 text-muted-foreground">
        <h2 className="text-sm font-medium">{title}</h2>
        {aside && <span className="ml-auto flex items-center gap-2 text-xs">{aside}</span>}
      </div>
      {children}
    </section>
  )
}
