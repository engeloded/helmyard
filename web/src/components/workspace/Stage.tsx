import { Columns2 } from 'lucide-react'
import { useCallback, useRef, useState, type CSSProperties } from 'react'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { idleCommands } from '@/lib/workspace/idle'
import { currentTab, focusPane, hasMany, isSplit, setRatio, tabOf, type Workspace } from '@/lib/workspace/state'
import { getWorkspace, setWorkspace } from '@/lib/workspace/store'
import { layOut, withRatio, type Box, type Path } from '@/lib/workspace/tree'
import { cn } from '@/lib/utils'
import { Dividers } from './Dividers'
import { PaneButtons } from './PaneControls'
import { PaneFrame } from './PaneFrame'
import { Picker } from './Picker'

interface StageProps {
  ws: Workspace
  desk: WorkspaceDesk
  nameOf: (pane: number) => string
  onNew: () => void
}

const FLASH_MS = 900
/** Half of the room between two panes. */
const GAP_PX = 3
const WHOLE: Box = { x: 0, y: 0, w: 100, h: 100 }

const placeOf = ({ x, y, w, h }: Box): CSSProperties => ({
  left: `calc(${x}% + ${GAP_PX}px)`,
  top: `calc(${y}% + ${GAP_PX}px)`,
  width: `calc(${w}% - ${2 * GAP_PX}px)`,
  height: `calc(${h}% - ${2 * GAP_PX}px)`,
})

/** The panes that were in view since the page was loaded. Those of a tab that was not are not made yet. */
function useSeen(ws: Workspace, inView: number[]): (id: number) => boolean {
  const [seen, setSeen] = useState<number[]>([])
  const fresh = inView.filter((id) => !seen.includes(id))
  if (fresh.length > 0) setSeen([...seen.filter((id) => ws.panes[id]), ...fresh])
  return (id) => seen.includes(id) || inView.includes(id)
}

/** Stage has the panes of all tabs side by side in the page, each at a place that is worked out from the
 *  layout. A frame that is moved in the page loads again, so none ever is: only its place changes. */
export function Stage({ ws, desk, nameOf, onNew }: StageProps) {
  const tab = currentTab(ws)
  const [drag, setDrag] = useState<{ tab: number; path: Path; ratio: number } | null>(null)
  const [flashing, setFlashing] = useState<number | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const flash = useCallback((id: number) => {
    clearTimeout(timer.current)
    setFlashing(id)
    timer.current = setTimeout(() => setFlashing(null), FLASH_MS)
  }, [])

  const boxes = new Map<number, Box>()
  /** Where the frames were before the line began to move. They get their new size at the end, so that a
   *  terminal is not made anew at every step. */
  const before = new Map<number, Box>()
  for (const each of ws.tabs) {
    const isDragged = drag?.tab === each.id
    for (const { id, ...box } of layOut(each.tree).panes) before.set(id, box)
    for (const { id, ...box } of layOut(isDragged ? withRatio(each.tree, drag.path, drag.ratio) : each.tree).panes) boxes.set(id, box)
    if (each.enlarged) boxes.set(each.focused, WHOLE)
  }
  const inTab = layOut(tab.tree)
  const wasSeen = useSeen(ws, inTab.panes.map(({ id }) => id))
  const inView = new Set(tab.enlarged ? [tab.focused] : inTab.panes.map(({ id }) => id))
  // By their ids, for a frame to keep its place in the page whatever happens to the others.
  const ids = Object.keys(ws.panes).map(Number).filter(wasSeen).sort((a, b) => a - b)
  const othersOf = (id: number) => Object.entries(ws.panes).flatMap(([other, { href }]) => (Number(other) !== id && href ? [href] : []))
  const lines = drag ? layOut(withRatio(tab.tree, drag.path, drag.ratio)).dividers : inTab.dividers

  return (
    <div data-stage className="relative mx-[3px] mb-[3px] min-h-0 flex-1" data-dragging={drag ? '' : undefined}>
      {ids.map((id) => {
        const { href } = ws.panes[id]
        const isShown = inView.has(id)
        const isFocused = tab.focused === id
        const own = tabOf(ws, id)!
        const many = hasMany(own)
        const box = boxes.get(id)!
        const still = before.get(id)!
        return (
          <section
            key={id}
            data-pane={id}
            data-focused={isShown && isFocused ? '' : undefined}
            aria-label={nameOf(id)}
            style={{ ...placeOf(box), visibility: isShown ? undefined : 'hidden' }}
            className={cn(
              'absolute overflow-hidden rounded-2xl border bg-background',
              many && isShown && isFocused ? 'border-primary shadow-[0_0_0_1px_hsl(var(--primary))]' : 'border-border',
              flashing === id && 'flash-pane',
            )}
          >
            {href === '' ? (
              <div className="flex h-full flex-col" onPointerDown={() => setWorkspace(focusPane(getWorkspace(), id))} onFocus={() => setWorkspace(focusPane(getWorkspace(), id))}>
                <header draggable={many} data-drag-pane={many ? id : undefined} className="flex h-[2.625rem] shrink-0 items-center gap-2 border-b border-border pl-3 pr-1.5">
                  <Columns2 aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1 truncate text-sm font-semibold">New pane</span>
                  {isSplit(ws) && <PaneButtons canEnlarge={many} isEnlarged={own.enlarged} onCommand={(command) => desk.command(command, id)} />}
                </header>
                <div className="min-h-0 flex-1">
                  <Picker id={id} ws={ws} desk={desk} onNew={onNew} onFlash={() => flash(id)} />
                </div>
              </div>
            ) : (
              <div className="h-full w-full" style={drag && isShown ? stillSize(still, box) : undefined}>
                <PaneFrame
                  id={id}
                  href={href}
                  title={nameOf(id)}
                  desk={desk}
                  onFlash={() => flash(id)}
                  place={{ many, enlarged: own.enlarged && own.focused === id, focused: isShown && isFocused, shown: isShown, idle: idleCommands(ws, id), others: othersOf(id) }}
                />
              </div>
            )}
          </section>
        )
      })}
      {!tab.enlarged && (
        <Dividers
          dividers={lines}
          onDrag={(path, ratio) => setDrag({ tab: tab.id, path, ratio })}
          onSet={(path, ratio) => setWorkspace(setRatio(getWorkspace(), tab.id, path, ratio))}
          onDrop={() => {
            if (drag) setWorkspace(setRatio(getWorkspace(), drag.tab, drag.path, drag.ratio))
            setDrag(null)
          }}
        />
      )}
      {/* Over the frames, for the pointer to keep its look. */}
      {drag && <div aria-hidden="true" className={cn('absolute inset-0 z-[2]', lines.find(({ path }) => path === drag.path)?.dir === 'row' ? 'cursor-col-resize' : 'cursor-row-resize')} />}
    </div>
  )
}

/** The gap and the border, which are the same however large a pane is. */
const EDGES_PX = 2 * GAP_PX + 2
const partOf = (was: number, now: number) => `calc((100% + ${EDGES_PX}px) * ${was / now} - ${EDGES_PX}px)`
/** The size that a frame had, as a part of what its pane has now. */
const stillSize = (still: Box, now: Box): CSSProperties => ({ width: partOf(still.w, now.w), height: partOf(still.h, now.h) })
