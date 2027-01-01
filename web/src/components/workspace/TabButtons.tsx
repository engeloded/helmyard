import { Columns2, Plus, Rows2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { askCommand } from '@/lib/workspace/ask'
import { useLabel, useShownKeys } from '@/lib/keys/store'
import { useCanSplit } from '@/lib/workspace/useCanSplit'

const ITEMS = [
  { command: 'split right', words: 'Split right', icon: Columns2 },
  { command: 'split down', words: 'Split down', icon: Rows2 },
] as const

function SplitItems() {
  const shown = useShownKeys()
  return ITEMS.map(({ command, words, icon: Icon }) => (
    <DropdownMenuItem key={command} className="min-tap-44 gap-2.5" onSelect={() => askCommand(command)}>
      <Icon aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      {words}
      <span aria-hidden="true" className="ml-auto pl-4 text-xs text-muted-foreground">
        {shown(command)}
      </span>
    </DropdownMenuItem>
  ))
}

/** SidebarSplitMenu starts the first split from the sidebar. */
export function SidebarSplitMenu({ side }: { side?: 'right' | 'bottom' }) {
  if (!useCanSplit()) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="Split this view" side={side}>
          <Button variant="outline" size="icon" className="min-tap-44 shrink-0" aria-label="Split this view">
            <Columns2 aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent side={side} align="start" className="min-w-52">
        <SplitItems />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** NewTabButton opens another tab, including when the workspace has yet to open. */
export function NewTabButton({ sidebar = false, side }: { sidebar?: boolean; side?: 'right' }) {
  const label = useLabel()
  if (!useCanSplit()) return null
  return (
    <Tip label={label('New tab', 'new tab')} side={side}>
      <Button variant={sidebar ? 'outline' : 'ghost'} size="icon" className="min-tap-44 shrink-0 text-muted-foreground" aria-label="New tab" onClick={() => askCommand('new tab')}>
        <Plus aria-hidden="true" className="h-5 w-5" />
      </Button>
    </Tip>
  )
}

/** The page of a session has a Split menu of its own. */
export function HeaderSplitMenu() {
  if (!useCanSplit()) return null
  const look = 'min-tap-44 text-muted-foreground'
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="Split this view">
          <Button variant="ghost" size="icon" className={look} aria-label="Split this view">
            <Columns2 aria-hidden="true" className="h-5 w-5" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-52">
        <SplitItems />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
