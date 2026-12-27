import { useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { ChevronRight, ImagePlus, Search, SquareSlash } from 'lucide-react'
import type { ChatCommand } from '@/api/types'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Sheet, SheetContent, SheetDescription, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import { useBackLayer } from '@/lib/backLayers'
import { cn } from '@/lib/utils'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { isOffered, type Catalogue } from './chatCommands'
import { Tip } from '@/components/ui/tip'

interface ChatMenuProps {
  catalogue: Catalogue
  /** Why nothing can be sent now, null when it can. */
  blocked: string | null
  /** Closes what is in the way, when that is a page the user opened. */
  onUnblock?: () => void
  /** The user is `sure` when the menu has asked. */
  onRun: (command: string, sure: boolean) => void
  /** Puts a command into the box, for the user to send. */
  onWrite: (command: string) => void
  /** The menu is gone after that, and the box takes the keys. */
  onWritten: () => void
  /** Adds a photo, where the button for that has no room beside the box. */
  onPhoto?: () => void
}

/** The agent's model reads the conversation for it. */
const USES_TOKENS = '/compact'

const asksFirst = (c: ChatCommand) => Boolean(c.loses || c.rule === 'default')
/** Any other can start a turn, so it only goes into the box. That holds for those not known here too. */
const goesOut = (c: ChatCommand) => Boolean(c.shows || asksFirst(c))

/** ChatMenu is the button for all that the session's agent can do by name, as the agent itself
 *  lists it. Nothing is sent before the user chooses. */
export function ChatMenu({ catalogue, blocked, onUnblock, onRun, onWrite, onWritten, onPhoto }: ChatMenuProps) {
  const touch = useCoarsePointer()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [unfolded, setUnfolded] = useState<string | null>(null)
  const [asking, setAsking] = useState<ChatCommand | null>(null)
  const field = useRef<HTMLInputElement>(null)
  const wrote = useRef(false)
  // The question before a command lies on the list.
  useBackLayer(open && asking !== null, () => setAsking(null))

  const show = (next: boolean) => {
    setOpen(next)
    setSearch('')
    setAsking(null)
    setUnfolded(null)
    if (next) catalogue.load()
  }
  const take = (act: () => void) => {
    flushSync(() => show(false)) // open, it would take the focus back from the box
    act()
  }
  const choose = (c: ChatCommand) => {
    if (asksFirst(c)) setAsking(c)
    else if (c.shows) take(() => onRun(c.name, false))
    else {
      wrote.current = true
      take(() => onWrite(c.name))
    }
  }
  const onCloseAutoFocus = (e: Event) => {
    if (!wrote.current) return
    wrote.current = false
    e.preventDefault()
    onWritten()
  }

  /** The arrows go through the field and the rows. In a menu Tab does the same, since it has no other use there. */
  const onKeyDownCapture = (e: KeyboardEvent<HTMLElement>) => {
    const by = e.key === 'ArrowDown' || (e.key === 'Tab' && !e.shiftKey) || (e.key === 'Enter' && e.target === field.current) ? 1 : e.key === 'ArrowUp' || e.key === 'Tab' ? -1 : 0
    if (by === 0 || e.nativeEvent.isComposing || (e.key === 'Tab' && touch)) return
    const rows = [...e.currentTarget.querySelectorAll<HTMLElement>('[data-row]:not(:disabled):not([data-disabled])')]
    const at = rows.indexOf(document.activeElement as HTMLElement) + by
    e.preventDefault()
    e.stopPropagation()
    if (at < 0) field.current?.focus()
    else rows[at]?.focus()
  }

  const offered = catalogue.commands?.filter((c) => isOffered(c) && c.rule !== 'model') ?? []
  const part = search.trim().toLowerCase()
  const found = part ? offered.filter((c) => `${c.name} ${c.description ?? ''}`.toLowerCase().includes(part)).sort((a, b) => Number(b.name.includes(part)) - Number(a.name.includes(part))) : []
  const groups = [
    { name: 'Commands', of: offered.filter((c) => c.rule !== 'first' && !c.skill) },
    { name: 'Skills', of: offered.filter((c) => c.skill) },
  ].filter((g) => g.of.length > 0)

  const why = blocked && (
    <div className="flex items-center justify-between gap-2">
      <p role="status" className="text-muted-foreground">{blocked}</p>
      {onUnblock && <Button data-row size="sm" variant="outline" className="min-tap-44 shrink-0" onClick={onUnblock}>Close it</Button>}
    </div>
  )
  const list = (Row: typeof SheetRow) => {
    const row = (c: ChatCommand) => (
      <Row key={c.name} disabled={blocked !== null && goesOut(c)} onChoose={() => choose(c)}>
        <span className="block max-w-full truncate font-medium">{c.name}</span>
        {c.description && <span className="line-clamp-2 text-[13px] text-muted-foreground">{c.description}</span>}
      </Row>
    )
    if (asking) {
      return (
        <div role="group" aria-label={`Run ${asking.name}?`} className="space-y-3 px-2 py-2 text-sm">
          <p className="font-medium">Run {asking.name}?</p>
          {asking.description && <p className="text-muted-foreground">{asking.description}</p>}
          {asking.name === USES_TOKENS && <p>The agent’s model reads the whole conversation for this, which uses tokens.</p>}
          {asking.rule === 'default' && <p>This also counts for new sessions, not only for this one.</p>}
          <div className="flex gap-2">
            <Button data-row size="sm" className="min-tap-44" disabled={blocked !== null} onClick={() => take(() => onRun(asking.name, true))}>Run {asking.name}</Button>
            <Button data-row autoFocus size="sm" variant="ghost" className="min-tap-44" onClick={() => setAsking(null)}>Back</Button>
          </div>
          {why}
        </div>
      )
    }
    return (
      <>
        <label className="relative mx-2 mb-1 block shrink-0">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
          <input
            ref={field}
            type="search"
            aria-label="Search commands"
            placeholder="Search commands"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            // A menu goes by the letters that are typed in it.
            onKeyDown={(e) => {
              if (e.key !== 'Escape') e.stopPropagation()
            }}
            className="h-11 w-full rounded-md border border-input bg-background pl-9 pr-3 text-base outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring md:pointer-fine:h-9 md:pointer-fine:text-sm"
          />
        </label>
        {why && <div className="px-2 py-1.5 text-sm">{why}</div>}
        {(!catalogue.commands || catalogue.loading) && (
          <p role="status" className="px-2 py-1.5 text-sm text-muted-foreground">
            {catalogue.failed ? 'The agent’s commands could not be read. Close this and try again.' : 'Loading commands…'}
          </p>
        )}
        {catalogue.commands && !catalogue.loading && !catalogue.failed && catalogue.commands.every((c) => c.skill) && (
          <p role="status" className="px-2 py-1.5 text-sm text-muted-foreground">The agent’s own commands could not be read. Type one into the box, or use Terminal.</p>
        )}
        {part && catalogue.commands && !catalogue.loading && found.length === 0 && <p role="status" className="px-2 py-1.5 text-sm text-muted-foreground">No command has this in its name or description.</p>}
        {part ? found.map(row) : (
          <>
            {onPhoto && (
              <Row onChoose={() => take(onPhoto)}>
                <span className="flex items-center gap-2.5 font-medium">
                  <ImagePlus className="h-4 w-4" />
                  Add a photo
                </span>
              </Row>
            )}
            {offered.filter((c) => c.rule === 'first').map(row)}
            {groups.map(({ name, of }) => (
              <div key={name} role="group" aria-label={name} className="shrink-0">
                <Row expanded={unfolded === name} onChoose={() => setUnfolded(unfolded === name ? null : name)}>
                  <span className="flex items-center gap-2.5 font-medium">
                    <ChevronRight className={cn('h-4 w-4 transition-transform motion-reduce:transition-none', unfolded === name && 'rotate-90')} />
                    {name}
                    <span className="font-normal tabular-nums text-muted-foreground">{of.length}</span>
                  </span>
                </Row>
                {unfolded === name && of.map(row)}
              </div>
            ))}
          </>
        )}
      </>
    )
  }

  const button = (
    <Tip label="Commands">
      <Button variant="ghost" size="sm" className="min-tap-44 h-9 w-9 shrink-0 p-0" aria-label="Commands">
        <SquareSlash className="h-4 w-4" />
      </Button>
    </Tip>
  )
  if (touch) {
    return (
      <Sheet open={open} onOpenChange={show}>
        <SheetTrigger asChild>{button}</SheetTrigger>
        {/* The search field would open the keyboard over half of the list. */}
        <SheetContent side="bottom" onOpenAutoFocus={(e) => e.preventDefault()} onCloseAutoFocus={onCloseAutoFocus} className="flex max-h-[85dvh] flex-col gap-0 overflow-y-auto rounded-t-xl px-2 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-4">
          <SheetTitle className="px-2 pr-12 text-base">Commands</SheetTitle>
          <SheetDescription className="px-2 pb-3 pr-12 text-[13px]">What the agent offers in this session.</SheetDescription>
          <div className="contents" onKeyDownCapture={onKeyDownCapture}>{list(SheetRow)}</div>
        </SheetContent>
      </Sheet>
    )
  }
  return (
    <DropdownMenu open={open} onOpenChange={show}>
      <DropdownMenuTrigger asChild>{button}</DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="start" aria-label="Commands" onCloseAutoFocus={onCloseAutoFocus} className="max-h-[min(34rem,var(--radix-dropdown-menu-content-available-height))] w-96 overflow-y-auto py-2">
        <div className="contents" onKeyDownCapture={onKeyDownCapture}>{list(MenuRow)}</div>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

interface RowProps {
  disabled?: boolean
  /** Set for a group. */
  expanded?: boolean
  onChoose: () => void
  children: ReactNode
}

function SheetRow({ disabled, expanded, onChoose, children }: RowProps) {
  return (
    <button
      data-row
      type="button"
      disabled={disabled}
      aria-expanded={expanded}
      onClick={onChoose}
      className="flex min-h-11 w-full shrink-0 flex-col justify-center rounded-md px-2 py-1.5 text-left text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60"
    >
      {children}
    </button>
  )
}

function MenuRow({ disabled, expanded, onChoose, children }: RowProps) {
  return (
    <DropdownMenuItem
      data-row
      disabled={disabled}
      aria-expanded={expanded}
      // A group and a question keep it open. The rest closes it by itself.
      onSelect={(e) => {
        e.preventDefault()
        onChoose()
      }}
      className="flex-col items-start justify-center gap-0"
    >
      {children}
    </DropdownMenuItem>
  )
}
