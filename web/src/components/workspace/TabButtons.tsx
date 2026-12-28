import { Columns2, PanelTop, Plus, Rows2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { askCommand } from '@/lib/workspace/ask'
import { keysOf, type Command } from '@/lib/workspace/shortcuts'
import { useCanSplit } from '@/lib/workspace/useCanSplit'

const ITEMS = [
  { command: 'new tab', words: 'New tab', key: 'T', icon: PanelTop },
  { command: 'split right', words: 'Split right', key: 'D', icon: Columns2 },
  { command: 'split down', words: 'Split down', key: 'S', icon: Rows2 },
] as const satisfies { command: Command; words: string; key: string; icon: typeof Plus }[]

const Items = ({ from = 0 }: { from?: number }) =>
  ITEMS.slice(from).map(({ command, words, key, icon: Icon }) => (
    <DropdownMenuItem key={command} className="min-tap-44 gap-2.5" onSelect={() => askCommand(command)}>
      <Icon aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      {words}
      <span aria-hidden="true" className="ml-auto pl-4 text-xs text-muted-foreground">
        {keysOf(key)}
      </span>
    </DropdownMenuItem>
  ))

/** TabMenu starts the first split or the second tab from the sidebar, where there is room for one button. */
export function TabMenu({ side }: { side?: 'right' | 'bottom' }) {
  if (!useCanSplit()) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="New tab or split" side={side}>
          <Button variant="outline" size="icon" className="min-tap-44 shrink-0" aria-label="New tab or split">
            <Columns2 aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent side={side} align="start" className="min-w-52">
        <Items />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** TabButtons are the same in the header. The page of a session has a Split menu of its own. */
export function TabButtons({ canSplitHere }: { canSplitHere: boolean }) {
  if (!useCanSplit()) return null
  const look = 'min-tap-44 text-muted-foreground'
  return (
    <>
      <Tip label={`New tab (${keysOf('T')})`}>
        <Button variant="ghost" size="icon" className={look} aria-label="New tab" onClick={() => askCommand('new tab')}>
          <Plus aria-hidden="true" className="h-5 w-5" />
        </Button>
      </Tip>
      {canSplitHere && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Tip label="Split this view">
              <Button variant="ghost" size="icon" className={look} aria-label="Split this view">
                <Columns2 aria-hidden="true" className="h-5 w-5" />
              </Button>
            </Tip>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-52">
            <Items from={1} />
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </>
  )
}
