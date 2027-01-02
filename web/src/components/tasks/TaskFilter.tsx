import { useState, type ReactNode } from 'react'
import * as DialogPrimitive from '@radix-ui/react-dialog'
import { SlidersHorizontal, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { layered } from '@/components/ui/layered'
import { Sheet, SheetContent, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import { Tip } from '@/components/ui/tip'
import { wordsFor, type Facet } from '@/lib/tasks/facets'
import { toggled, type TasksSearch } from '@/lib/tasks/search'
import { useMediaQuery } from '@/lib/useMediaQuery'
import { cn } from '@/lib/utils'

/** So many values of a facet stand there before somebody asks for all. */
const VALUES_SHOWN = 12

interface Props {
  facets: Facet[]
  search: TasksSearch
  onSearch: (next: TasksSearch) => void
}

const Popover = layered(DialogPrimitive.Root)
const chosenIn = ({ where = {} }: TasksSearch) => Object.entries(where).flatMap(([id, values]) => values.map((value) => ({ id, value })))

function FacetValues({ facet, sought, search, onSearch }: { facet: Facet; sought: string } & Omit<Props, 'facets'>) {
  const [isLong, setLong] = useState(false)
  const chosen = search.where?.[facet.id] ?? []
  const fitting = facet.values.filter(({ label }) => `${facet.name} ${label}`.toLowerCase().includes(sought.trim().toLowerCase()))
  if (fitting.length === 0) return null
  // What is chosen stays in sight, also beyond the first ones.
  const shown = isLong ? fitting : fitting.filter(({ value }, at) => at < VALUES_SHOWN || chosen.includes(value))
  return (
    <fieldset className="min-w-0 space-y-1.5">
      <legend className="text-xs font-medium text-muted-foreground">{facet.name}</legend>
      {facet.id === 'labels' && chosen.length > 1 && (
        <button type="button" className="min-tap-44 text-xs underline underline-offset-2" onClick={() => onSearch({ ...search, every: search.every ? undefined : true })}>
          {search.every ? 'With all of them. Change to any' : 'With any of them. Change to all'}
        </button>
      )}
      <div className="flex flex-wrap gap-1.5">
        {shown.map(({ value, label, count }) => (
          <button
            key={value}
            type="button"
            aria-pressed={chosen.includes(value)}
            onClick={() => onSearch(toggled(search, facet.id, value))}
            className={cn(
              'min-tap-44 inline-flex max-w-full items-center gap-1.5 rounded-full border border-input px-2.5 py-1 text-left text-xs hover:bg-accent/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
              chosen.includes(value) && 'border-primary bg-accent font-medium',
            )}
          >
            <span className="min-w-0 break-words">{label}</span>
            {count > 0 && <span className="tabular-nums text-muted-foreground">{count}</span>}
          </button>
        ))}
        {shown.length < fitting.length && (
          <button type="button" className="min-tap-44 px-1.5 text-xs underline underline-offset-2" onClick={() => setLong(true)}>
            All {fitting.length}
          </button>
        )}
      </div>
    </fieldset>
  )
}

function Values({ facets, ...rest }: Props) {
  const [sought, setSought] = useState('')
  return (
    <>
      <Input type="search" aria-label="Find a value" placeholder="Find a value" className="min-tap-44 rounded-full text-base md:text-sm" value={sought} onChange={(event) => setSought(event.target.value)} />
      {facets.map((facet) => (
        <FacetValues key={facet.id} facet={facet} sought={sought} {...rest} />
      ))}
    </>
  )
}

/** The button that opens all that the list can be filtered by: below it, or from the bottom of a
 *  phone, where `more` joins it. */
export function TaskFilter({ open, onOpen, more, ...rest }: Props & { open: boolean; onOpen: (open: boolean) => void; more: ReactNode }) {
  const isWide = useMediaQuery('(min-width: 768px)')
  const count = chosenIn(rest.search).length
  const button = (
    <Button variant="outline" size="sm" className="min-tap-44">
      <SlidersHorizontal aria-hidden="true" className="mr-1.5 h-4 w-4" />
      {count > 0 ? `Filter · ${count}` : 'Filter'}
    </Button>
  )
  if (!isWide) {
    return (
      <Sheet open={open} onOpenChange={onOpen}>
        <SheetTrigger asChild>{button}</SheetTrigger>
        <SheetContent side="bottom" aria-describedby={undefined} className="max-h-[85dvh] space-y-4 overflow-y-auto overscroll-contain p-5">
          <SheetTitle>Filter</SheetTitle>
          {more}
          <Values {...rest} />
        </SheetContent>
      </Sheet>
    )
  }
  return (
    <Popover open={open} onOpenChange={onOpen} modal={false}>
      <div className="relative">
        <DialogPrimitive.Trigger asChild>{button}</DialogPrimitive.Trigger>
        <DialogPrimitive.Content
          aria-describedby={undefined}
          className="absolute left-0 top-full z-40 mt-2 max-h-[min(36rem,70dvh)] w-[26rem] space-y-4 overflow-y-auto overscroll-contain rounded-2xl border border-border bg-popover p-4 text-popover-foreground shadow-md outline-none"
        >
          <DialogPrimitive.Title className="sr-only">Filter</DialogPrimitive.Title>
          <Values {...rest} />
        </DialogPrimitive.Content>
      </div>
    </Popover>
  )
}

/** What the list is filtered by now, each with a way out. */
export function ChosenFilters({ facets, search, onSearch }: Props) {
  const chosen = chosenIn(search)
  if (chosen.length === 0) return null
  return (
    <ul aria-label="Filtered by" className="flex flex-wrap items-center gap-1.5">
      {chosen.map(({ id, value }) => {
        const words = wordsFor(facets, id, value)
        return (
          <li key={`${id} ${value}`} className="inline-flex min-w-0 max-w-full items-center rounded-full bg-muted pl-2.5 text-xs">
            <span className="min-w-0 break-words py-1">{words}</span>
            <Tip label="Remove">
              <button
                type="button"
                aria-label={`Do not filter by ${words}`}
                className="min-tap-44 inline-flex items-center justify-center rounded-full p-1.5 text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                onClick={() => onSearch(toggled(search, id, value))}
              >
                <X aria-hidden="true" className="h-3 w-3" />
              </button>
            </Tip>
          </li>
        )
      })}
      <li>
        <Button variant="ghost" size="sm" className="min-tap-44 h-7 px-2 text-xs" onClick={() => onSearch({ ...search, where: undefined, every: undefined })}>
          Clear
        </Button>
      </li>
    </ul>
  )
}
