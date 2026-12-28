import { Check, ChevronDown } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import type { EditorChoice } from '@/hooks/useEditorFolder'
import { folderName } from '@/lib/folderName'
import { cn } from '@/lib/utils'

/** EditorFolderMenu chooses the worktree that the editor opens for a session. There is nothing to
 *  choose in a repository without a second one. */
export function EditorFolderMenu({ editor: { data, choose }, className }: { editor: EditorChoice; className?: string }) {
  if (!data || data.worktrees.length < 2) return null
  const item = (value: string, checked: boolean, name: string, note?: string) => (
    <DropdownMenuItem key={value} role="menuitemradio" aria-checked={checked} className="min-tap-44 gap-2" onSelect={() => choose(value)}>
      <Check aria-hidden="true" className={cn('h-4 w-4 shrink-0', !checked && 'invisible')} />
      <span className="min-w-0">
        <span className="block truncate">{name}</span>
        {note && <span className="block truncate text-xs text-muted-foreground">{note}</span>}
      </span>
    </DropdownMenuItem>
  )
  return (
    <DropdownMenu>
      <Tip label="Choose the folder of the editor">
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="sm" className={cn('min-tap-44 h-7 w-7 shrink-0 p-0', className)} aria-label="Choose the folder of the editor">
            <ChevronDown aria-hidden="true" className="h-4 w-4" />
          </Button>
        </DropdownMenuTrigger>
      </Tip>
      <DropdownMenuContent align="start" className="max-h-[60vh] max-w-[min(20rem,calc(100vw-2rem))] overflow-y-auto">
        {item('', !data.chosen, 'Automatic', data.chosen ? undefined : `Now ${folderName(data.folder)}`)}
        <DropdownMenuSeparator />
        {data.worktrees.map((tree) => item(tree.folder, data.chosen && data.folder === tree.folder, tree.branch, `${folderName(tree.folder)}${tree.main ? ' · main checkout' : ''}`))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
