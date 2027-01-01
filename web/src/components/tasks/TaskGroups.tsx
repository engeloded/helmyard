import { useState } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { TaskSection } from '@/lib/tasks/arrange'
import { TaskRow, type RowContext } from './TaskRow'

/** So many rows of a section are drawn at once. */
export const ROWS_DRAWN = 200

function Section({ section, isFolded, onFoldSection, ...context }: { section: TaskSection; isFolded: boolean; onFoldSection: () => void } & RowContext) {
  const [drawn, setDrawn] = useState(ROWS_DRAWN)
  const Chevron = isFolded ? ChevronRight : ChevronDown
  return (
    <section aria-label={section.title} className="min-w-0">
      <h2>
        <button
          type="button"
          aria-expanded={!isFolded}
          onClick={onFoldSection}
          className="min-tap-44 flex w-full items-center gap-1.5 rounded-lg px-1.5 py-1 text-left text-sm font-medium text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Chevron aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 break-words">{section.title}</span>
          <span className="text-xs font-normal tabular-nums">{section.lines.filter((line) => !line.isPassed).length}</span>
        </button>
      </h2>
      {!isFolded && (
        <div className="glass mt-1 overflow-hidden rounded-[1.375rem]">
          <ul className="divide-y divide-border">
            {section.lines.slice(0, drawn).map((line) => (
              <TaskRow key={line.task.key} line={line} {...context} />
            ))}
          </ul>
          {section.lines.length > drawn && (
            <Button variant="ghost" className="min-tap-44 w-full rounded-none" onClick={() => setDrawn(drawn + ROWS_DRAWN)}>
              Show {Math.min(ROWS_DRAWN, section.lines.length - drawn)} more of {section.lines.length}
            </Button>
          )}
        </div>
      )}
    </section>
  )
}

/** The tickets in their sections, one below the other or side by side. */
export function TaskGroups({ sections, columns, ...context }: { sections: TaskSection[]; columns: boolean } & RowContext) {
  return (
    <div className={columns ? 'flex snap-x items-start gap-4 overflow-x-auto pb-3 [&>section]:w-[min(20rem,85vw)] [&>section]:shrink-0 [&>section]:snap-start' : 'space-y-5'}>
      {sections.map((section) => (
        <Section key={section.id} section={section} {...context} isFolded={context.folded.has(section.id)} onFoldSection={() => context.onFold(section.id)} />
      ))}
    </div>
  )
}
