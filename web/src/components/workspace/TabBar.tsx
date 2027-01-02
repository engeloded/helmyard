import { Plus, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { useSessionSource } from '@/hooks/useSessionSource'
import { attendToNone } from '@/lib/workspace/frames'
import { pageOf, tabWaits } from '@/lib/workspace/names'
import { useShortcut } from '@/lib/keys/hear'
import { useLabel, useShownKeys } from '@/lib/keys/store'
import { moveTab, renameTab, type Tab } from '@/lib/workspace/state'
import { getWorkspace, setWorkspace, useWorkspaceState } from '@/lib/workspace/store'
import { leavesOf } from '@/lib/workspace/tree'
import { cn } from '@/lib/utils'
import { usePointMenu } from './OpenIn'
import { useTabDrop } from './useTabDrop'
import { LOOKS } from '@/lib/sessionState'

const LONGEST_NAME = 60

/** The box for the name of a tab. An empty one gives back the name that it had by itself. */
function NameBox({ tab, name, onDone }: { tab: Tab; name: string; onDone: (byKey: boolean) => void }) {
  // The box loses the focus as it goes, too.
  const isDone = useRef(false)
  const done = (value: string, byKey = false) => {
    if (isDone.current) return
    isDone.current = true
    if (value !== name) setWorkspace(renameTab(getWorkspace(), tab.id, value))
    onDone(byKey)
  }
  return (
    <input
      aria-label="Name of the tab"
      defaultValue={name}
      maxLength={LONGEST_NAME}
      autoFocus
      onFocus={(event) => event.target.select()}
      onBlur={(event) => done(event.target.value)}
      onKeyDown={(event) => {
        if (event.key !== 'Enter' && event.key !== 'Escape') return
        // The tab gets the focus at once, and the rest of the key would press it.
        event.preventDefault()
        done(event.key === 'Enter' ? event.currentTarget.value : name, true)
      }}
      className="mx-1.5 w-full min-w-0 rounded-md border border-ring bg-background px-1.5 py-0.5 text-sm outline-none"
    />
  )
}

interface TabItemProps {
  tab: Tab
  name: string
  href: string
  waits: boolean
  isCurrent: boolean
  /** The last tab stays. */
  canClose: boolean
  desk: WorkspaceDesk
  /** Its place, and how many there are. */
  at: number
  of: number
  /** What something dragged over the bar would do here. */
  mark?: 'before' | 'after' | 'onto'
}

function TabItem({ tab, name, href, waits, isCurrent, canClose, desk, at, of, mark }: TabItemProps) {
  const [isNaming, setNaming] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  /** Whoever named it by the keys is at the tab again. */
  const isReturning = useRef(false)
  useEffect(() => {
    if (!isNaming && isReturning.current) button.current?.focus()
    isReturning.current = false
  }, [isNaming])
  const rename = () => {
    attendToNone()
    setNaming(true)
  }
  useShortcut({ command: 'rename tab', act: rename, at: (target) => target !== null && target === button.current })
  const renameKeys = useShownKeys()('rename tab')
  // The box comes once the menu has gone, which would take the focus from it.
  const isRenaming = useRef(false)
  const point = usePointMenu(
    <>
      <DropdownMenuItem className="min-tap-44" onSelect={() => (isRenaming.current = true)}>
        Rename
        <span aria-hidden="true" className="ml-auto pl-4 text-xs text-muted-foreground">
          {renameKeys}
        </span>
      </DropdownMenuItem>
      {at > 0 && (
        <DropdownMenuItem className="min-tap-44" onSelect={() => setWorkspace(moveTab(getWorkspace(), tab.id, at - 1))}>
          Move left
        </DropdownMenuItem>
      )}
      {at < of - 1 && (
        <DropdownMenuItem className="min-tap-44" onSelect={() => setWorkspace(moveTab(getWorkspace(), tab.id, at + 2))}>
          Move right
        </DropdownMenuItem>
      )}
      {canClose && (
        <DropdownMenuItem className="min-tap-44" onSelect={() => desk.closeTab(tab.id)}>
          Close
        </DropdownMenuItem>
      )}
    </>,
    (event) => {
      if (!isRenaming.current) return
      isRenaming.current = false
      event.preventDefault()
      rename()
    },
  )
  const count = leavesOf(tab.tree).length
  const { icon: Icon } = pageOf(href)
  return (
    <li
      data-tab={tab.id}
      data-drag-tab={isNaming ? undefined : tab.id}
      draggable={!isNaming}
      data-mark={mark}
      className={cn(
        mark === 'before' && 'before:absolute before:inset-y-1 before:left-0 before:w-0.5 before:bg-primary',
        mark === 'after' && 'after:absolute after:inset-y-1 after:right-0 after:w-0.5 after:bg-primary',
        mark === 'onto' && '!border-primary bg-primary/15',
        'group/tab relative flex h-9 w-52 min-w-24 items-center rounded-xl border',
        isCurrent ? 'border-border bg-card text-foreground' : 'border-transparent text-muted-foreground hover:bg-foreground/5',
      )}
      // The middle button closes, as on the tabs of a browser.
      onContextMenu={point.onContextMenu}
      onAuxClick={(event) => event.button === 1 && desk.closeTab(tab.id)}
    >
      {isNaming ? (
        <NameBox
          tab={tab}
          name={name}
          onDone={(byKey) => {
            isReturning.current = byKey
            setNaming(false)
          }}
        />
      ) : (
        <button
          type="button"
          aria-current={isCurrent ? 'true' : undefined}
          title={`${name}. Double-click${renameKeys && ` or ${renameKeys}`} to rename.`}
          onClick={() => desk.selectTab(tab.id)}
          ref={button}
          onDoubleClick={rename}
          className="flex h-full min-w-0 flex-1 select-none items-center gap-2 rounded-xl pl-3 text-left text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {waits ? <StateDot tone={LOOKS.needs_you.tone} label="needs you" /> : <Icon aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />}
          <span className="min-w-0 truncate">{name}</span>
          {count > 1 && (
            <span className="shrink-0 rounded-md border border-border px-1 text-xs tabular-nums text-muted-foreground">
              {count}
              <span className="sr-only"> panes</span>
            </span>
          )}
        </button>
      )}
      {canClose && (
        <Tip label="Close the tab. Its sessions keep running.">
          <Button variant="ghost" size="sm" aria-label={`Close the tab ${name}`} onClick={() => desk.closeTab(tab.id)} className="mr-1 h-7 w-7 shrink-0 rounded-lg p-0 text-muted-foreground">
            <X aria-hidden="true" className="h-3.5 w-3.5" />
          </Button>
        </Tip>
      )}
      {point.menu}
    </li>
  )
}

/** TabBar has the tabs of the window, and what makes more of them. */
export function TabBar({ desk }: { desk: WorkspaceDesk }) {
  const ws = useWorkspaceState()
  const { sessions } = useSessionSource()
  const drop = useTabDrop(ws, desk)
  const withKeys = useLabel()
  return (
    <div data-tab-bar {...drop.handlers} className="flex h-[2.875rem] shrink-0 items-center gap-1 px-2 md:[@media(max-height:360px)_and_(pointer:fine)]:h-9">
      <ul aria-label="Tabs" className="no-scrollbar flex min-w-0 items-center gap-1 overflow-x-auto">
        {ws.tabs.map((tab, index) => {
          const { href } = ws.panes[tab.focused]
          const name = tab.name ?? `Tab ${tab.number}`
          return <TabItem key={tab.id} tab={tab} name={name} href={href} waits={tabWaits(ws, tab, sessions)} isCurrent={tab.id === ws.current} canClose={ws.tabs.length > 1} desk={desk} at={index} of={ws.tabs.length} mark={drop.markOf(index)} />
        })}
      </ul>
      <Tip label={withKeys('New tab', 'new tab')}>
        <Button variant="ghost" size="sm" className={cn('min-tap-44 h-9 w-9 shrink-0 p-0 text-muted-foreground', drop.isNew && 'border border-primary bg-primary/15')} aria-label="New tab" onClick={() => desk.command('new tab')}>
          <Plus aria-hidden="true" className="h-4 w-4" />
        </Button>
      </Tip>
    </div>
  )
}
