import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import * as DialogPrimitive from '@radix-ui/react-dialog'
import { Search } from 'lucide-react'
import { Marked } from '@/components/Marked'
import { Dialog, DialogOverlay, DialogPortal } from '@/components/ui/dialog'
import { usePaletteItems } from '@/hooks/usePaletteItems'
import { paletteSections, type PaletteItem } from '@/lib/paletteItems'
import { newTab } from '@/lib/servers'
import { SEARCH_MAX_LENGTH } from '@/lib/sessionsSearch'
import { cn } from '@/lib/utils'

/** CommandPalette finds a session, a project, a page or an action by a few letters, and goes there. */
export function CommandPalette({ onClose, onNew, onResume }: { onClose: () => void; onNew: () => void; onResume: () => void }) {
  const [query, setQuery] = useState('')
  // The chosen one by its id: the list changes under it while answers come.
  const [chosen, setChosen] = useState('')
  const listId = useId()
  const listRef = useRef<HTMLDivElement>(null)
  const sections = paletteSections(usePaletteItems(query, onNew, onResume), query)
  const items = sections.flatMap((section) => section.items)
  const at = Math.max(0, items.findIndex((item) => item.id === chosen))
  const active = items[at] as PaletteItem | undefined
  const idOf = (item: PaletteItem) => `${listId}-${items.indexOf(item)}`

  useEffect(() => {
    listRef.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [active?.id])

  const run = (item: PaletteItem | undefined) => {
    if (!item) return
    onClose()
    item.run()
  }
  const onKeyDown = (event: KeyboardEvent) => {
    // Enter can be what ends the writing of a character.
    if (event.nativeEvent.isComposing) return
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key]
    if (step && items.length > 0) setChosen(items[(at + step + items.length) % items.length].id)
    else if (event.key === 'Enter') run(active)
    else return
    event.preventDefault()
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogPortal>
        <DialogOverlay />
        <DialogPrimitive.Content
          data-palette
          aria-describedby={undefined}
          className="fixed inset-x-2 top-2 z-50 mx-auto flex max-h-[min(34rem,75dvh)] max-w-xl flex-col overflow-hidden rounded-[1.375rem] border border-border bg-card shadow-lg data-[state=open]:animate-in data-[state=open]:fade-in-0 md:top-[14vh] pointer-coarse:max-h-[60dvh]"
        >
          <DialogPrimitive.Title className="sr-only">Search or start anything</DialogPrimitive.Title>
          <div className="flex shrink-0 items-center gap-3 border-b border-border px-4">
            <Search aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
            <input
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-activedescendant={active && idOf(active)}
              aria-autocomplete="list"
              aria-label="Search or start anything"
              placeholder="Sessions, projects, actions and settings"
              className="h-14 min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted-foreground"
              value={query}
              maxLength={SEARCH_MAX_LENGTH}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              onChange={(e) => {
                setQuery(e.target.value)
                setChosen('')
              }}
              onKeyDown={onKeyDown}
            />
            <DialogPrimitive.Close className="min-tap-44 shrink-0 rounded-full px-2 text-xs text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
              Close
            </DialogPrimitive.Close>
          </div>
          <div ref={listRef} id={listId} role="listbox" aria-label="What was found" className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-2">
            {items.length === 0 && <p className="px-3 py-8 text-center text-sm text-muted-foreground">Nothing matches.</p>}
            {sections.map(({ title, items: found }) => (
              <div key={title} role="group" aria-label={title} className="pb-1.5">
                <p aria-hidden="true" className="px-3 pb-1 pt-1.5 text-xs text-muted-foreground">
                  {title}
                </p>
                {found.map((item) => (
                  <Option key={item.id} id={idOf(item)} item={item} query={query} active={item === active} onPoint={() => setChosen(item.id)} onRun={() => (item.href ? onClose() : run(item))} />
                ))}
              </div>
            ))}
          </div>
        </DialogPrimitive.Content>
      </DialogPortal>
    </Dialog>
  )
}

interface OptionProps {
  id: string
  item: PaletteItem
  query: string
  active: boolean
  onPoint: () => void
  onRun: () => void
}

function Option({ id, item, query, active, onPoint, onRun }: OptionProps) {
  const Icon = item.icon
  // A link goes there by itself, so that a click with a key held does what it does on any link.
  const [Row, link] = item.href ? (['a', { href: item.href, tabIndex: -1, ...newTab }] as const) : (['div', {}] as const)
  return (
    // The keys are taken by the input, which keeps the focus.
    <Row
      {...link}
      id={id}
      role="option"
      aria-selected={active}
      onPointerMove={() => !active && onPoint()}
      onClick={onRun}
      className={cn('flex min-h-11 cursor-pointer items-center gap-3 rounded-xl px-3 py-1.5 text-sm', active && 'bg-accent text-accent-foreground')}
    >
      <Icon aria-hidden="true" className={cn('h-4 w-4 shrink-0', item.urgent ? 'text-warning-foreground' : 'text-muted-foreground')} />
      <span className="max-w-[65%] shrink-0 truncate font-medium">
        <Marked text={item.label} query={item.last ? '' : query} />
      </span>
      {item.hint && <span className="ml-auto min-w-0 truncate text-xs text-muted-foreground">{item.hint}</span>}
    </Row>
  )
}
