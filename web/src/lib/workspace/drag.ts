import { useSyncExternalStore } from 'react'
import { appHref } from './clicks'
import { showDragCard } from './dragCard'
import type { DraggedInPane } from './messages'

// What is dragged now. The window holds it, and it is the truth: the data of the event only has to be there.

export type Dragged = { kind: 'page'; href: string } | { kind: 'pane'; id: number } | { kind: 'tab'; id: number }

/** For the browsers that drag nothing without data. No input takes a drop of this type. */
const TYPE = 'application/x-sessionbay-drag'

let now: Dragged | null = null
const listeners = new Set<() => void>()

export const getDragged = () => now

export function setDragged(next: Dragged | null) {
  if (next === now) return
  now = next
  listeners.forEach((listener) => listener())
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}
export const useDragged = () => useSyncExternalStore(subscribe, getDragged)

/** What a pane says of its drag, as the window holds it. */
export const draggedFrom = (pane: number, what: DraggedInPane): Dragged | null =>
  what === null ? null : what === 'pane' ? { kind: 'pane', id: pane } : { kind: 'page', href: what.href }

/** What a drag from that element is of, and what stands for it: a link of the app, the header of a pane or a tab. */
function draggedAt(element: Element): { what: Dragged; source: HTMLElement } | null {
  const link = element.closest<HTMLAnchorElement>('a[href]')
  if (link) {
    const href = appHref(link)
    return href === null ? null : { what: { kind: 'page', href }, source: link }
  }
  const pane = element.closest<HTMLElement>('[data-drag-pane]')
  if (pane) return { what: { kind: 'pane', id: Number(pane.dataset.dragPane) }, source: pane }
  const tab = element.closest<HTMLElement>('[data-drag-tab]')
  return tab && { what: { kind: 'tab', id: Number(tab.dataset.dragTab) }, source: tab }
}

/** Says what is dragged from this document, and with null that it is over. */
export function hearDrags(say: (what: Dragged | null) => void): () => void {
  let source: EventTarget | null = null
  let timer: number | undefined
  const end = () => {
    if (!source) return
    source.removeEventListener('dragend', end)
    source = null
    window.clearTimeout(timer)
    say(null)
  }
  const start = (event: DragEvent) => {
    const { target, dataTransfer } = event
    const element = target instanceof Element ? target : target instanceof Node ? target.parentElement : null
    const found = !event.defaultPrevented && element && draggedAt(element)
    if (!found || !target) return
    const { what } = found
    end()
    dataTransfer?.setData(TYPE, what.kind)
    if (dataTransfer) showDragCard(dataTransfer, found.source)
    // A link keeps what it allows by itself, such as a drop on another window.
    if (dataTransfer && what.kind !== 'page') dataTransfer.effectAllowed = 'move'
    source = target
    // On the element itself, which hears its end also once it is taken off the page.
    target.addEventListener('dragend', end)
    // Chrome gives a drag up when the page changes while it starts.
    timer = window.setTimeout(() => say(what))
  }
  // The pointer says nothing while something is dragged, so any word of it means that nothing is.
  const proofs = ['pointermove', 'pointerdown'] as const
  document.addEventListener('dragstart', start)
  window.addEventListener('drop', end)
  proofs.forEach((type) => window.addEventListener(type, end, true))
  return () => {
    end()
    document.removeEventListener('dragstart', start)
    window.removeEventListener('drop', end)
    proofs.forEach((type) => window.removeEventListener(type, end, true))
  }
}
