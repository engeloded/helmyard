import { Check } from 'lucide-react'
import { useId } from 'react'
import { viewChoice, type View } from '@/lib/view'
import { cn } from '@/lib/utils'

const VIEWS: { value: View; name: string; about: string }[] = [
  { value: 'full', name: 'Full', about: 'Everything at a glance. A session takes the whole window.' },
  { value: 'simple', name: 'Simple', about: 'Your sessions stay on the side, what needs you first.' },
]

const block = 'absolute rounded-[4px]'

/** A small drawing of a view, in the colours of the page. */
function Picture({ view }: { view: View }) {
  return (
    <span aria-hidden="true" className="relative mb-3 block h-24 overflow-hidden rounded-lg border border-border bg-background sm:h-32">
      {view === 'full' ? (
        <>
          <span className={cn(block, 'left-[5%] top-[8%] h-[12%] w-[34%] bg-muted-foreground/50')} />
          {[0, 1, 2, 3, 4, 5].map((i) => (
            <span key={i} className={cn(block, 'h-[20%] w-[28%] bg-secondary')} style={{ left: `${5 + (i % 3) * 31}%`, top: `${i < 3 ? 30 : 56}%` }} />
          ))}
          <span className="absolute left-[7%] top-[34%] h-1.5 w-2.5 rounded-full bg-signal" />
          <span className="absolute bottom-[7%] left-[28%] h-[11%] w-[44%] rounded-full bg-accent" />
        </>
      ) : (
        <>
          <span className="absolute inset-y-0 left-0 w-[30%] border-r border-border bg-secondary" />
          <span className={cn(block, 'left-[3%] top-[8%] h-[10%] w-[24%] bg-primary')} />
          <span className="absolute left-[3%] top-[31%] h-1.5 w-2.5 rounded-full bg-signal" />
          {[30, 43, 56, 69].map((top) => (
            <span key={top} className={cn(block, 'left-[9%] h-[7%] w-[18%] bg-muted-foreground/50')} style={{ top: `${top}%` }} />
          ))}
          <span className={cn(block, 'left-[40%] top-[16%] h-[44%] w-[50%] bg-secondary')} />
          <span className={cn(block, 'bottom-[8%] left-[40%] h-[12%] w-[50%] bg-secondary')} />
        </>
      )}
    </span>
  )
}

/** ViewChoice shows the two views to choose from. It counts at once, and for this browser. */
export function ViewChoice({ className }: { className?: string }) {
  const id = useId()
  const view = viewChoice.use()
  return (
    <fieldset aria-describedby={`${id}-about`} className={cn('min-w-0', className)}>
      <legend className="text-sm font-medium">View</legend>
      <p id={`${id}-about`} className="mb-3 mt-0.5 text-xs text-muted-foreground">
        For this browser only, so your phone and your desk can differ. Both views have the same pages and the same links.
      </p>
      <div className="grid grid-cols-2 gap-3">
        {VIEWS.map(({ value, name, about }) => (
          <label
            key={value}
            className="relative block cursor-pointer rounded-2xl border border-input bg-background/40 p-2.5 text-sm has-[:checked]:border-ring has-[:checked]:shadow-[0_0_0_1px_hsl(var(--ring))] has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring has-[:focus-visible]:ring-offset-2 has-[:focus-visible]:ring-offset-background sm:p-3"
          >
            <input type="radio" name={id} value={value} checked={view === value} aria-describedby={`${id}-${value}`} onChange={() => viewChoice.set(value)} className="absolute inset-0 z-10 cursor-pointer opacity-0" />
            <Picture view={value} />
            <span className="flex items-center gap-1.5 font-medium">
              {name}
              {view === value && <Check aria-hidden="true" className="h-4 w-4" />}
            </span>
            <span id={`${id}-${value}`} className="block text-xs text-muted-foreground">
              {about}
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}
