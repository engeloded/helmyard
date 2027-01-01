import { useEffect, useRef, useState, type DragEvent } from 'react'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { setDragged, useDragged } from '@/lib/workspace/drag'
import { mayBeNewTab, planOnTab, type Target } from '@/lib/workspace/drop'
import { roomFor } from '@/lib/workspace/room'
import { moveTab, type Workspace } from '@/lib/workspace/state'
import { getWorkspace, setWorkspace } from '@/lib/workspace/store'

/** How long something stays over a tab until that tab is shown. */
const SHOW_AFTER_MS = 500

/** Where a drop on the bar of tabs goes: for a tab its new place, else a tab or a new one. */
export type BarDrop = { before: number } | { tab: number; to: Target } | { to: 'new tab' }

/** useTabDrop has the bar of tabs take what is dragged over it. */
export function useTabDrop(ws: Workspace, desk: WorkspaceDesk) {
  const what = useDragged()
  const [found, setFound] = useState<BarDrop | null>(null)
  const pending = useRef<{ tab: number; timer: number } | null>(null)

  const show = (tab: number | undefined) => {
    if (pending.current?.tab === tab) return
    window.clearTimeout(pending.current?.timer)
    pending.current = tab === undefined ? null : { tab, timer: window.setTimeout(() => desk.selectTab(tab), SHOW_AFTER_MS) }
  }
  const clear = () => {
    show(undefined)
    setFound(null)
  }
  useEffect(() => {
    if (!what) clear()
  })

  const find = (event: DragEvent): BarDrop | null => {
    if (!what) return null
    const item = event.target instanceof Element ? event.target.closest<HTMLElement>('[data-tab]') : null
    const id = item ? Number(item.dataset.tab) : undefined
    if (what.kind === 'tab') {
      // By the middles of the tabs, for the gap between two of them to count as well.
      const middles = [...event.currentTarget.querySelectorAll('[data-tab]')].map((tab) => tab.getBoundingClientRect()).map(({ left, width }) => left + width / 2)
      return { before: middles.filter((middle) => event.clientX > middle).length }
    }
    if (id === undefined) return mayBeNewTab(ws, what) ? { to: 'new tab' } : null
    const to = planOnTab(ws, what, id, (pane) => roomFor(ws, pane))
    return to && { tab: id, to }
  }

  const onDragOver = (event: DragEvent) => {
    const next = find(event)
    setFound(next)
    const item = event.target instanceof Element ? event.target.closest<HTMLElement>('[data-tab]') : null
    // Also a tab where nothing can be dropped is shown, for a place in it.
    show(item && what && what.kind !== 'tab' && Number(item.dataset.tab) !== ws.current ? Number(item.dataset.tab) : undefined)
    if (!next || !what) return
    event.preventDefault()
    event.dataTransfer.dropEffect = what.kind === 'page' ? 'link' : 'move'
  }
  const onDrop = (event: DragEvent) => {
    const next = find(event)
    clear()
    if (!what) return
    event.preventDefault()
    setDragged(null)
    if (!next) return
    if ('to' in next) desk.drop(what, next.to)
    else if (what.kind === 'tab') setWorkspace(moveTab(getWorkspace(), what.id, next.before))
  }
  const onDragLeave = (event: DragEvent) => {
    if (!(event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget))) clear()
  }

  /** Where the line of a tab that is moved goes, and whether something lands on this tab. */
  const markOf = (index: number): 'before' | 'after' | 'onto' | undefined => {
    if (!what || !found) return undefined
    if ('before' in found) return found.before === index ? 'before' : found.before === ws.tabs.length && index === ws.tabs.length - 1 ? 'after' : undefined
    return 'tab' in found && found.tab === ws.tabs[index].id ? 'onto' : undefined
  }
  return { handlers: { onDragEnter: onDragOver, onDragOver, onDragLeave, onDrop }, markOf, isNew: Boolean(what && found && 'to' in found && !('tab' in found)) }
}
