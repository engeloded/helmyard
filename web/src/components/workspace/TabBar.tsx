import { Columns2, Plus, Rows2, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { useSessionSource } from '@/hooks/useSessionSource'
import { attendToNone, useTitles } from '@/lib/workspace/frames'
import { nameOfPane, pageOf, tabWaits } from '@/lib/workspace/names'
import { keysOf } from '@/lib/workspace/shortcuts'
import { renameTab, type Tab } from '@/lib/workspace/state'
import { getWorkspace, setWorkspace, useWorkspaceState } from '@/lib/workspace/store'
import { leavesOf } from '@/lib/workspace/tree'
import { cn } from '@/lib/utils'
import { usePointMenu } from './OpenIn'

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
}

function TabItem({ tab, name, href, waits, isCurrent, canClose, desk }: TabItemProps) {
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
  // The box comes once the menu has gone, which would take the focus from it.
  const isRenaming = useRef(false)
  const point = usePointMenu(
    <>
      <DropdownMenuItem className="min-tap-44" onSelect={() => (isRenaming.current = true)}>
        Rename
        <span aria-hidden="true" className="ml-auto pl-4 text-xs text-muted-foreground">
          F2
        </span>
      </DropdownMenuItem>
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
      className={cn(
        'group/tab flex h-9 w-52 min-w-24 items-center rounded-xl border',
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
          title={`${name}. Double-click or F2 to rename.`}
          onClick={() => desk.selectTab(tab.id)}
          ref={button}
          onDoubleClick={rename}
          onKeyDown={(event) => {
            if (event.key !== 'F2') return
            event.preventDefault()
            rename()
          }}
          className="flex h-full min-w-0 flex-1 select-none items-center gap-2 rounded-xl pl-3 text-left text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {waits ? <StateDot tone="waiting" label="needs you" /> : <Icon aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />}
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
  const titles = useTitles()
  const buttons = [
    { command: 'split right', label: 'Split right', keys: 'D', Icon: Columns2 },
    { command: 'split down', label: 'Split down', keys: 'S', Icon: Rows2 },
  ] as const
  const look = 'min-tap-44 h-9 w-9 shrink-0 p-0 text-muted-foreground'
  return (
    <div data-tab-bar className="flex h-[2.875rem] shrink-0 items-center gap-1 px-2 md:[@media(max-height:360px)_and_(pointer:fine)]:h-9">
      <ul aria-label="Tabs" className="no-scrollbar flex min-w-0 items-center gap-1 overflow-x-auto">
        {ws.tabs.map((tab) => {
          const { href } = ws.panes[tab.focused]
          const name = tab.name ?? nameOfPane(href, titles[tab.focused], sessions)
          return <TabItem key={tab.id} tab={tab} name={name} href={href} waits={tabWaits(ws, tab, sessions)} isCurrent={tab.id === ws.current} canClose={ws.tabs.length > 1} desk={desk} />
        })}
      </ul>
      <Tip label={`New tab (${keysOf('T')})`}>
        <Button variant="ghost" size="sm" className={look} aria-label="New tab" onClick={() => desk.command('new tab')}>
          <Plus aria-hidden="true" className="h-4 w-4" />
        </Button>
      </Tip>
      <span className="flex-1" />
      {buttons.map(({ command, label, keys, Icon }) => (
        <Tip key={command} label={`${label} (${keysOf(keys)})`}>
          <Button variant="ghost" size="sm" className={look} aria-label={label} onClick={() => desk.command(command)}>
            <Icon aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      ))}
    </div>
  )
}
