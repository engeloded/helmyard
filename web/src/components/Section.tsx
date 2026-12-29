import { ChevronRight } from 'lucide-react'
import { useId, useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

interface SectionProps {
  title: string
  aside?: ReactNode
  badge?: ReactNode
  className?: string
  collapsible?: boolean
  overview?: boolean
  children: ReactNode
}

/** A part of a page under its name, with what belongs beside the name at the end of the line. */
export function Section({ title, aside, badge, className, collapsible = false, overview = false, children }: SectionProps) {
  const id = useId()
  const [open, setOpen] = useState(true)
  return (
    <section aria-label={title} className={cn('min-w-0', className)}>
      <div className={cn('mb-1.5 flex min-h-8 flex-wrap items-center gap-x-2 gap-y-0', !overview && 'gap-x-3 px-1.5 text-muted-foreground')}>
        <h2 className={overview ? 'text-[19px] font-semibold leading-tight tracking-tight' : 'text-sm font-medium'}>
          {collapsible ? (
            <button
              type="button"
              className="flex min-h-9 min-tap-44 items-center gap-1.5 rounded-md pr-2 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              aria-controls={id}
              aria-expanded={open}
              onClick={() => setOpen(!open)}
            >
              <ChevronRight aria-hidden="true" className={cn('h-4 w-4 shrink-0', open && 'rotate-90')} />
              {title}
            </button>
          ) : title}
        </h2>
        {badge}
        {aside && <div className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">{aside}</div>}
      </div>
      {collapsible ? <div id={id} hidden={!open}>{children}</div> : children}
    </section>
  )
}
