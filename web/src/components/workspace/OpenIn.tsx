import { AppWindow, Columns2, CornerDownRight, PanelTop, Rows2, type LucideIcon } from 'lucide-react'
import { useState, type MouseEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { isMac } from '@/lib/platform'
import { openPageAt } from '@/lib/workspace/ask'
import type { OpenPlace } from '@/lib/workspace/messages'
import { useCanSplit } from '@/lib/workspace/useCanSplit'

interface Choice {
  place: OpenPlace
  words: string
  /** What it is called where the words alone say too little. */
  name?: string
  keys?: () => string
  icon: LucideIcon
}

const CHOICES: Choice[] = [
  { place: 'here', words: 'Open here', icon: CornerDownRight },
  { place: 'right', words: 'Split right', icon: Columns2 },
  { place: 'down', words: 'Split down', icon: Rows2 },
  { place: 'tab', words: 'New tab', name: 'Open in new tab', keys: () => (isMac() ? '⌘ click' : 'Ctrl click'), icon: PanelTop },
  { place: 'window', words: 'New window', name: 'Open in new window', keys: () => 'Shift click', icon: AppWindow },
]

/** The places where a page can open, as items of a menu. */
export function OpenInItems({ href }: { href: string }) {
  const canSplit = useCanSplit()
  const windows = useNewWindows()
  const open = (place: OpenPlace) => (canSplit ? openPageAt({ href, place }) : openInNewWindow(href))
  return CHOICES.filter(({ place }) => (place === 'window' ? windows : canSplit)).map(({ place, words, name, keys, icon: Icon }) => (
    <DropdownMenuItem key={place} className="min-tap-44 gap-2.5" aria-label={name} onSelect={() => open(place)}>
      <Icon aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      {words}
      {keys && canSplit && (
        <span aria-hidden="true" className="ml-auto pl-4 text-xs text-muted-foreground">
          {keys()}
        </span>
      )}
    </DropdownMenuItem>
  ))
}

/** usePointMenu is a menu that a right-click opens at the pointer. Where there are no tabs and panes the
 *  browser's own stays. `onClosed` may keep the focus from going back to where it was. */
export function usePointMenu(items: ReactNode | ((returnFocus: HTMLElement | null) => ReactNode), onClosed?: (event: Event) => void) {
  const canSplit = useCanSplit()
  const [at, setAt] = useState<{ x: number; y: number; returnFocus: HTMLElement | null } | null>(null)
  const [isOpen, setOpen] = useState(false)
  const onContextMenu = (event: MouseEvent) => {
    // A menu that is open is a part of the row for React, and not on the screen.
    if (!canSplit || !event.currentTarget.contains(event.target as Node)) return
    event.preventDefault()
    const returnFocus = event.currentTarget.querySelector<HTMLElement>('a[href], button')
    setAt({ x: event.clientX, y: event.clientY, returnFocus })
    setOpen(true)
  }
  const menu = at && (
    <DropdownMenu open={isOpen} onOpenChange={setOpen}>
      {/* At the root, for no parent to move it. */}
      {createPortal(
        <DropdownMenuTrigger asChild>
          <span aria-hidden="true" tabIndex={-1} className="pointer-events-none fixed h-0 w-0" style={{ left: at.x, top: at.y }} />
        </DropdownMenuTrigger>,
        document.body,
      )}
      <DropdownMenuContent align="start" sideOffset={2} className="min-w-52" onCloseAutoFocus={onClosed}>
        {typeof items === 'function' ? items(at.returnFocus) : items}
      </DropdownMenuContent>
    </DropdownMenu>
  )
  return { onContextMenu, menu }
}
