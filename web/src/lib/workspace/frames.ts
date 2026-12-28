import { useSyncExternalStore } from 'react'
import { frameName } from './pane'
import type { ToPane } from './messages'

// What the window does to a pane that is on the screen, apart from the layout itself.

export interface Frame {
  send: (message: ToPane) => void
  /** Gives it the keyboard. */
  focus: () => void
  /** Shows for a moment which one it is. */
  flash: () => void
}

const frames = new Map<number, Frame>()
/** A pane that is asked for before it is drawn. */
let awaited: { id: number; flash: boolean } | null = null

const attendTo = (frame: Frame, flash: boolean) => {
  frame.focus()
  if (flash) frame.flash()
}

export function takeFrame(id: number, frame: Frame): () => void {
  frames.set(id, frame)
  if (awaited?.id === id) {
    attendTo(frame, awaited.flash)
    awaited = null
  }
  return () => {
    if (frames.get(id) === frame) frames.delete(id)
  }
}

export const sendTo = (id: number, message: ToPane) => frames.get(id)?.send(message)

/** Goes to a pane with the keyboard, after whatever closes now has given the focus back. */
export function attend(id: number, flash = false) {
  awaited = { id, flash }
  requestAnimationFrame(() => {
    const frame = frames.get(id)
    if (awaited?.id !== id || !frame) return
    awaited = null
    attendTo(frame, flash)
  })
}

/** The keyboard is needed elsewhere now. */
export function attendToNone() {
  awaited = null
}

// The titles of the pages. They are not stored: they can have words of a session's name.
let titles: Readonly<Record<number, string>> = {}
const listeners = new Set<() => void>()

export function setTitle(id: number, title: string) {
  if (titles[id] === title) return
  titles = { ...titles, [id]: title }
  listeners.forEach((listener) => listener())
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}
export const useTitles = () => useSyncExternalStore(subscribe, () => titles)

// The panes in which somebody types into a terminal or a chat.
let typing: ReadonlySet<number> = new Set()
const typingListeners = new Set<() => void>()

export function setTyping(id: number, isTyping: boolean) {
  if (typing.has(id) === isTyping) return
  typing = new Set(isTyping ? [...typing, id] : [...typing].filter((other) => other !== id))
  typingListeners.forEach((listener) => listener())
}

export const onTyping = (listener: () => void) => {
  typingListeners.add(listener)
  return () => void typingListeners.delete(listener)
}

/** Whether an element is the frame of such a pane. */
export const isTypedIn = (element: Element | null) => element instanceof HTMLIFrameElement && [...typing].some((id) => frameName(id) === element.name)
