import { cn } from '@/lib/utils'
import { IN_PANE } from '@/lib/workspace/pane'
import type { SessionView } from './sessionView'

const LABELS: Record<SessionView, string> = { chat: 'Chat', terminal: 'Terminal' }

/** SessionViewSwitch changes between the two ways to look at a session. */
export function SessionViewSwitch({ view, onView }: { view: SessionView | null; onView: (view: SessionView) => void }) {
  return (
    <div role="group" aria-label="View" className="flex shrink-0 rounded-full border border-input bg-card/80 p-0.5 text-[13px] font-medium md:p-[3px] md:text-sm">
      {(['chat', 'terminal'] as const).map((v) => (
        <button
          key={v}
          type="button"
          aria-pressed={v === view}
          onClick={() => onView(v)}
          className={cn(
            // The bar is 48 px high, so the area to tap reaches beyond what is drawn.
            'relative h-9 rounded-full px-3 max-[429px]:px-2 after:absolute after:-inset-y-1.5 after:inset-x-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:px-3.5 md:pointer-fine:h-[30px] md:pointer-fine:after:hidden',
            IN_PANE && 'pointer-fine:h-6 pointer-fine:px-2.5 pointer-fine:after:hidden md:pointer-fine:h-6 md:pointer-fine:px-2.5',
            v === view ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {LABELS[v]}
        </button>
      ))}
    </div>
  )
}
