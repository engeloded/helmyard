import { useEffect, useState, type CSSProperties, type DragEvent } from 'react'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { setDragged, useDragged, type Dragged } from '@/lib/workspace/drag'
import { planDrop, zoneAt, type Target, type Zone } from '@/lib/workspace/drop'
import { roomFor, stageElement } from '@/lib/workspace/room'
import { currentTab } from '@/lib/workspace/state'
import { useWorkspaceState } from '@/lib/workspace/store'
import { layOut, type PaneBox } from '@/lib/workspace/tree'

const WHOLE = { x: 0, y: 0, w: 100, h: 100 }

interface Found {
  to: Exclude<Target, 'new tab'>
  label: string
  style: CSSProperties
}

/** The half of a pane that a side leaves to what is dropped, or all of it. */
function landing({ x, y, w, h }: PaneBox, place: Zone): CSSProperties {
  const isBeside = place === 'left' || place === 'right'
  const isOver = place === 'up' || place === 'down'
  return {
    left: `${place === 'right' ? x + w / 2 : x}%`,
    top: `${place === 'down' ? y + h / 2 : y}%`,
    width: `${isBeside ? w / 2 : w}%`,
    height: `${isOver ? h / 2 : h}%`,
  }
}

function Layer({ what, desk }: { what: Dragged; desk: WorkspaceDesk }) {
  const ws = useWorkspaceState()
  const [at] = useState(() => stageElement()?.getBoundingClientRect())
  const [found, setFound] = useState<Found | null>(null)
  // The pointer says nothing while something is dragged. This holds also for a pane that went away.
  useEffect(() => {
    const over = () => setDragged(null)
    window.addEventListener('pointermove', over, true)
    window.addEventListener('pointerdown', over, true)
    return () => {
      window.removeEventListener('pointermove', over, true)
      window.removeEventListener('pointerdown', over, true)
    }
  }, [])
  if (!at) return null

  const find = (event: DragEvent): Found | null => {
    const tab = currentTab(ws)
    const panes = tab.enlarged ? [{ id: tab.focused, ...WHOLE }] : layOut(tab.tree).panes
    const hit = zoneAt(panes, ((event.clientX - at.left) / at.width) * 100, ((event.clientY - at.top) / at.height) * 100)
    const plan = hit && planDrop(ws, what, hit.box.id, hit.zone, roomFor(ws, hit.box.id))
    return plan && { to: { pane: hit.box.id, place: plan.place }, label: plan.label, style: landing(hit.box, plan.place) }
  }
  const over = (event: DragEvent) => {
    const next = find(event)
    setFound(next)
    if (!next) return
    event.preventDefault()
    event.dataTransfer.dropEffect = what.kind === 'page' ? 'link' : 'move'
  }
  const drop = (event: DragEvent) => {
    event.preventDefault()
    const next = find(event)
    setDragged(null)
    if (next) desk.drop(what, next.to)
  }

  return (
    <div
      aria-hidden="true"
      data-drop-layer
      className="fixed z-40"
      style={{ left: at.left, top: at.top, width: at.width, height: at.height }}
      onDragEnter={over}
      onDragOver={over}
      onDragLeave={() => setFound(null)}
      onDrop={drop}
    >
      {found && (
        <div data-drop-zone={found.to.place} className="pointer-events-none absolute flex items-center justify-center rounded-2xl border-2 border-primary bg-primary/20" style={found.style}>
          <span className="rounded-lg bg-primary px-2.5 py-1 text-sm font-medium text-primary-foreground">{found.label}</span>
        </div>
      )}
    </div>
  )
}

/** DropLayer lies over the panes while something is dragged, and shows where it would land. */
export function DropLayer({ desk }: { desk: WorkspaceDesk }) {
  const what = useDragged()
  return what && <Layer what={what} desk={desk} />
}
