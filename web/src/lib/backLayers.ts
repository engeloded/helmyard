import { useEffect, useRef, useSyncExternalStore } from 'react'
import { IN_PANE } from './workspace/pane'

// The Back button of a phone or a browser closes what lies on top. Each open layer has a history
// entry of its own, a copy of the page's, so Back lands on the page and only closes the layer. The
// router never hears of these entries.
//
// This module is loaded before the router makes its history, which keeps the history methods of
// that moment: the ones patched here.
//
// With tabs and panes, the frames of a window share one history. A step back that takes away the entry
// of a layer could then be one of another pane, so layers have no entries there: Back goes to the page
// before, and closes them with the page.

interface Layer {
  close: () => void
}

interface EntryState {
  __TSR_key?: string
  /** How many layers this entry and the ones below it hold open. */
  __layer?: number
}

const layers: Layer[] = []
let hasEntries = !IN_PANE
/** How many layers have an entry of their own. */
const wanted = () => (hasEntries ? layers.length : 0)

/** Whether a layer that opens gets an entry in the history. */
export function giveLayersEntries(give: boolean) {
  hasEntries = give
  schedule()
}
/** Whether the history has the steps of other panes too, so that a step back could be one of theirs. */
export const sharesHistory = () => !hasEntries
const listeners = new Set<() => void>()
const changed = () => listeners.forEach((listener) => listener())
const listen = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

/** Whether any layer is open. */
export const useHasLayers = () => useSyncExternalStore(listen, () => layers.length > 0)

/** Whether the page stands on an entry of a layer. */
export const onLayerEntry = () => depth() > 0
const state = () => window.history.state as (EntryState & object) | null
const depth = () => state()?.__layer ?? 0

/** The key of the page that the open layers have their entries on. */
let guarded: string | undefined
/** The key of the page that the router shows. */
let routed = state()?.__TSR_key
/** A step through the entries of layers that was asked for here and has not happened yet. */
let pending: {
  key?: string
  /** What was written meanwhile, for when it has happened. */
  writes: (() => void)[]
  then?: () => void
} | null = null
/** So many entries of layers that Back left are still ahead. */
let ahead = 0
let scheduled: ReturnType<typeof setTimeout> | undefined

const push = window.history.pushState.bind(window.history)
const replace = window.history.replaceState.bind(window.history)

const withoutLayer = (next: unknown, layer = 0) => {
  if (!next || typeof next !== 'object') return next
  const { __layer: _, ...rest } = next as EntryState
  return layer > 0 ? { ...rest, __layer: layer } : rest
}

function travel(steps: number, then?: () => void) {
  pending = { key: state()?.__TSR_key, writes: [], then }
  setTimeout(() => window.history.go(steps), 60)
}

/** What the router or a page writes into the history. */
function write(replaces: boolean, next: unknown, unused: string, url?: string | URL | null) {
  routed = (next as EntryState | null)?.__TSR_key
  ahead = 0
  const apply = () => {
    const at = depth()
    // The entry of a layer stays one while the address does.
    const same = url == null || new URL(url, window.location.href).href === window.location.href
    // A page that is opened from inside a layer takes the place of the layer's entry.
    if (replaces) replace(withoutLayer(next, same ? at : 0), unused, url)
    else (at > 0 ? replace : push)(withoutLayer(next), unused, url)
    schedule()
  }
  if (pending) return void pending.writes.push(apply)
  // Another address in place of the page: the entry of the page itself has to take it.
  if (replaces && depth() > 0 && url != null && new URL(url, window.location.href).href !== window.location.href) {
    travel(-depth())
    pending!.writes.push(apply)
    return
  }
  apply()
}

window.history.pushState = (next: unknown, unused: string, url?: string | URL | null) => write(false, next, unused, url)
window.history.replaceState = (next: unknown, unused: string, url?: string | URL | null) => write(true, next, unused, url)

/** Brings the history to as many entries as there are open layers. */
function sync() {
  clearTimeout(scheduled)
  scheduled = undefined
  if (pending) return
  const have = depth()
  if (have > wanted()) return travel(wanted() - have)
  const want = wanted() - have
  // An entry that Back has just left is gone to again, not made anew: a browser may skip the entry
  // before one that was made without a tap, and the next Back would leave the page.
  if (want > 0 && ahead > 0 && state()?.__TSR_key === guarded) {
    const steps = Math.min(want, ahead)
    ahead -= steps
    return travel(steps)
  }
  if (want > 0) ahead = 0
  for (let layer = have + 1; layer <= wanted(); layer++) push({ ...state(), __layer: layer }, '')
  if (layers.length > 0) guarded = state()?.__TSR_key
}

/** Later, so that one layer that gives way to another keeps its entry. */
function schedule() {
  if (scheduled === undefined && (wanted() > 0 || depth() > 0)) scheduled = setTimeout(sync)
}

function onPop(event: PopStateEvent) {
  const to = event.state as EntryState | null
  const at = to?.__layer ?? 0
  const key = to?.__TSR_key
  // The router hears of a step only when it does not show that page yet.
  const swallow = () => event.stopImmediatePropagation()
  if (pending) {
    const { key: expected, writes, then } = pending
    pending = null
    if (key === expected) {
      if (writes.length > 0 || key === routed) swallow()
      else routed = key
      writes.forEach((apply) => apply())
      then?.()
      schedule()
      return
    }
  }
  if (!hasEntries && at === 0) {
    routed = key
    closeLayers()
  } else if (layers.length > at && key === guarded && key === routed) {
    swallow()
    ahead += layers.length - at
    closeLayers(at)
    // One that does not close gets its entry again.
    schedule()
  } else if (at > layers.length) {
    // An entry of a layer that is gone, such as after a page was opened from two layers deep.
    swallow()
    travel(layers.length - at)
  } else {
    routed = key
  }
}

window.addEventListener('popstate', onPop, { capture: true })
// A reload keeps the entries and forgets the layers.
schedule()

const closeLayers = (from = 0) => {
  for (const layer of layers.slice(from).reverse()) layer.close()
}

/** Closes the layer on top, if it has no entry that a step back would leave. */
export function closeTopLayer(): boolean {
  if (hasEntries || layers.length === 0) return false
  closeLayers(layers.length - 1)
  return true
}

/** Takes the entries of the layers out of the history, and then goes on. */
export function leaveLayers(then: () => void) {
  const have = depth()
  if (pending) {
    const { then: first } = pending
    pending.then = () => {
      first?.()
      then()
    }
  } else if (have === 0) then()
  else travel(-have, then)
}

/** While `open`, Back calls `close` and goes nowhere. */
export function useBackLayer(open: boolean, close: () => void) {
  const latest = useRef(close)
  latest.current = close
  useEffect(() => {
    if (!open) return
    const layer = { close: () => latest.current() }
    layers.push(layer)
    changed()
    // At once, since a Back can follow right away. Where one layer gives way to another, the entry is there.
    if (wanted() > depth()) sync()
    return () => {
      layers.splice(layers.indexOf(layer), 1)
      changed()
      schedule()
    }
  }, [open])
}
