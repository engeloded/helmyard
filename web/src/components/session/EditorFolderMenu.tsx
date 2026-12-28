import { Check, ChevronDown } from 'lucide-react'
import { useEffect, useRef, useState, type ComponentProps } from 'react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import type { EditorFolder } from '@/api/client'
import type { EditorChoice } from '@/hooks/useEditorFolder'
import { folderName } from '@/lib/folderName'
import { cn } from '@/lib/utils'

/** From this many worktrees on there is a box to filter them. */
const MANY = 8

/** EditorFolderMenu chooses the worktree that the editor opens for a session. There is nothing to
 *  choose in a repository without a second one. */
export function EditorFolderMenu({ editor: { data, choose }, className }: { editor: EditorChoice; className?: string }) {
  if (!data || data.worktrees.length < 2) return null
  return (
    <DropdownMenu>
      <Tip label="Choose the folder of the editor">
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="sm" className={cn('min-tap-44 h-7 w-7 shrink-0 p-0', className)} aria-label="Choose the folder of the editor">
            <ChevronDown aria-hidden="true" className="h-4 w-4" />
          </Button>
        </DropdownMenuTrigger>
      </Tip>
      <DropdownMenuContent align="start" className="flex max-h-[min(70dvh,var(--radix-dropdown-menu-content-available-height))] w-80 max-w-[calc(100vw-2rem)] flex-col">
        <Worktrees data={data} choose={choose} />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** What the open menu holds, so that the filter is empty the next time. */
function Worktrees({ data, choose }: { data: EditorFolder; choose: (folder: string) => void }) {
  const [filter, setFilter] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const isMany = data.worktrees.length > MANY
  // After the menu has taken the focus. Not on a touch screen, where the keyboard would cover the list.
  useEffect(() => {
    if (window.matchMedia?.('(pointer: coarse)').matches) return
    const timer = setTimeout(() => input.current?.focus())
    return () => clearTimeout(timer)
  }, [])
  // The menu focuses what the mouse is over, which would take the typing from the filter.
  const still: Partial<ComponentProps<typeof DropdownMenuItem>> = isMany ? { onPointerMove: (e) => e.preventDefault(), onPointerLeave: (e) => e.preventDefault() } : {}
  const item = (value: string, checked: boolean, name: string, note?: string) => (
    <DropdownMenuItem
      key={value}
      {...still}
      role="menuitemradio"
      aria-checked={checked}
      className="min-tap-44 shrink-0 gap-2 hover:bg-accent"
      onSelect={() => choose(value)}
      onKeyDown={(e) => {
        if (!isMany || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return
        if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
        // Focus moves before a following Enter can select the previous worktree.
        e.preventDefault()
        const items = Array.from(e.currentTarget.parentElement?.querySelectorAll<HTMLElement>('[role="menuitemradio"]') ?? [])
        const current = items.indexOf(e.currentTarget)
        if (e.key === 'ArrowUp' && current === 0) input.current?.focus()
        else items[current + (e.key === 'ArrowUp' ? -1 : 1)]?.focus()
      }}
    >
      <Check aria-hidden="true" className={cn('h-4 w-4 shrink-0', !checked && 'invisible')} />
      <span className="min-w-0">
        <span className="block truncate">{name}</span>
        {note && <span className="block truncate text-xs text-muted-foreground">{note}</span>}
      </span>
    </DropdownMenuItem>
  )
  // The one that opens now, then the main checkout, then as the daemon has them: the last used first.
  const rank = (tree: EditorFolder['worktrees'][number]) => (tree.folder === data.folder ? 0 : tree.main ? 1 : 2)
  const wanted = filter.trim().toLowerCase()
  const shown = data.worktrees
    .filter((tree) => `${tree.branch} ${folderName(tree.folder)}`.toLowerCase().includes(wanted))
    .sort((a, b) => rank(a) - rank(b))
  return (
    <>
      {isMany && (
        <Input
          ref={input}
          aria-label="Filter the worktrees"
          placeholder="Filter"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          // The menu would take the letters for its own search. Escape still closes it.
          onKeyDown={(e) => {
            if (e.key === 'Escape') return
            e.stopPropagation()
            if (e.key !== 'ArrowDown') return
            e.preventDefault()
            e.currentTarget.parentElement?.querySelector<HTMLElement>('[role="menuitemradio"]')?.focus()
          }}
          className="mb-1 h-9 shrink-0"
        />
      )}
      <div className="min-h-0 overflow-y-auto">
        {item('', !data.chosen, 'Automatic', data.chosen ? undefined : `Now ${folderName(data.folder)}`)}
        <DropdownMenuSeparator />
        {shown.map((tree) => item(tree.folder, data.chosen && data.folder === tree.folder, tree.branch, `${folderName(tree.folder)}${tree.main ? ' · main checkout' : ''}`))}
        {!shown.length && <p className="px-2.5 py-1.5 text-sm text-muted-foreground">No worktree matches.</p>}
      </div>
    </>
  )
}
