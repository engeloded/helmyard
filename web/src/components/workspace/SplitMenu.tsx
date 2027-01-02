import { AppWindow, Code, Columns2, Ellipsis, MessageSquare, PanelTop, Rows2, SquareTerminal } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import * as Menu from '@radix-ui/react-dropdown-menu'
import type { Session } from '@/api/types'
import type { SessionView } from '@/components/chat/sessionView'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { usePanePlace } from '@/hooks/usePane'
import { editorElsewhere, editorPagePath, editorTarget } from '@/lib/editor'
import { serverOf } from '@/lib/serverRef'
import { sessionHref } from '@/lib/workspace/address'
import { useShownKeys } from '@/lib/keys/store'
import { askCommand, openPageAt } from '@/lib/workspace/ask'
import { useCanSplit } from '@/lib/workspace/useCanSplit'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

const ITEM = 'min-tap-44 gap-2.5'
const ICON = 'h-4 w-4 shrink-0 text-muted-foreground'

type Where = 'right' | 'down'

export const MenuHeading = ({ children }: { children: ReactNode }) => <Menu.Label className="px-2.5 pb-1 pt-1.5 text-xs text-muted-foreground">{children}</Menu.Label>

const Keys = ({ of }: { of: string }) => (
  <span aria-hidden="true" className="ml-auto pl-4 text-xs text-muted-foreground">
    {of}
  </span>
)

/** On which side the next pane goes. The menu stays open for what goes there. */
function SideChoice({ side, onSide }: { side: Where; onSide: (side: Where) => void }) {
  return (
    <Menu.RadioGroup value={side} onValueChange={(value) => onSide(value as Where)} className="m-1 flex rounded-full border border-input p-0.5" aria-label="Where">
      {(['right', 'down'] as const).map((value) => (
        <Menu.RadioItem
          key={value}
          value={value}
          onSelect={(event) => event.preventDefault()}
          className={cn(
            'min-tap-44 flex h-7 flex-1 cursor-default items-center justify-center gap-1.5 whitespace-nowrap rounded-full px-1.5 text-sm font-medium text-muted-foreground outline-none data-[highlighted]:text-foreground data-[highlighted]:ring-2 data-[highlighted]:ring-ring',
            value === side && 'bg-accent text-foreground',
          )}
        >
          {value === 'right' ? <Columns2 aria-hidden="true" className="h-3.5 w-3.5" /> : <Rows2 aria-hidden="true" className="h-3.5 w-3.5" />}
          {value === 'right' ? 'To the right' : 'Below'}
        </Menu.RadioItem>
      ))}
    </Menu.RadioGroup>
  )
}

interface SplitMenuProps {
  /** The session of the page, and how it is shown. */
  session?: Session
  view?: SessionView | null
  /** The folder that the editor opens for it, once it is known. */
  editorFolder?: string
  /** Its words are left out where the line has no room. */
  className?: string
}

/** SplitMenu puts something beside the page, or takes the page elsewhere. */
export function SplitMenu({ session, view, editorFolder, className }: SplitMenuProps) {
  const { healthz } = useShell()
  const { many } = usePanePlace()
  const [side, setSide] = useState<Where>('right')
  const movesToTab = useRef(false)
  const shown = useShownKeys()
  if (!useCanSplit()) return null
  const hasEditor = session && healthz?.editor?.installed && !serverOf(session.id)
  const target = session && editorTarget(session, editorFolder)
  const elsewhere = session && editorElsewhere(session.cwd, editorFolder)
  const other = view === 'chat' ? 'terminal' : 'chat'
  const OtherIcon = other === 'chat' ? MessageSquare : SquareTerminal
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="Split, or move this">
          <Button variant="ghost" size="sm" className={cn('h-8 shrink-0 gap-1.5 px-2 text-sm text-muted-foreground', className)} aria-label="Split">
            <Columns2 aria-hidden="true" className="h-4 w-4" />
            <span className="hidden sm:inline">Split</span>
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        className="w-64"
        onCloseAutoFocus={(event) => {
          if (!movesToTab.current) return
          // Move once the menu has finished closing, so focus goes to the pane.
          movesToTab.current = false
          event.preventDefault()
          askCommand('to a new tab')
        }}
      >
        <MenuHeading>Put next to this</MenuHeading>
        <SideChoice side={side} onSide={setSide} />
        {hasEditor && target && (
          <DropdownMenuItem className={ITEM} onSelect={() => openPageAt({ href: editorPagePath(target.folder, target.session), place: side })}>
            <Code aria-hidden="true" className={ICON} />
            <span className="truncate">Editor in {elsewhere ?? 'this folder'}</span>
          </DropdownMenuItem>
        )}
        {session && view && (
          <DropdownMenuItem className={ITEM} onSelect={() => openPageAt({ href: sessionHref(session.id, other), place: side, alongside: true })}>
            <OtherIcon aria-hidden="true" className={ICON} />
            {other === 'chat' ? 'Chat' : 'Terminal'} of this session
          </DropdownMenuItem>
        )}
        <DropdownMenuItem className={ITEM} onSelect={() => askCommand(side === 'right' ? 'split right' : 'split down')}>
          <Ellipsis aria-hidden="true" className={ICON} />
          {session ? 'Something else…' : 'Choose what goes there…'}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <MenuHeading>Move this</MenuHeading>
        {many && (
          <DropdownMenuItem className={ITEM} onSelect={() => (movesToTab.current = true)}>
            <PanelTop aria-hidden="true" className={ICON} />
            To a new tab
            <Keys of={shown('to a new tab')} />
          </DropdownMenuItem>
        )}
        <DropdownMenuItem className={ITEM} onSelect={() => askCommand('to a new window')}>
          <AppWindow aria-hidden="true" className={ICON} />
          To a new window
          <Keys of={shown('to a new window')} />
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
