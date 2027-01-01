import { hear, post, readToPane, type FromPane, type PanePlace, type ToPane } from './messages'

// The side of a pane. A pane is this app in a frame of its own, inside a window that has the tabs.

const NAME = 'sessionbay-pane-'

/** The name of the frame, which stays with it over every page it shows. */
export const frameName = (id: number) => `${NAME}${id}`

const readIsPane = () => {
  try {
    return window.parent !== window && window.name.startsWith(NAME) && window.parent.location.origin === window.location.origin
  } catch {
    return false // of another origin, which may not hold this page at all
  }
}

/** Whether this page is a pane. It never changes while the page is loaded. */
export const IN_PANE = readIsPane()

let place: PanePlace = { many: false, enlarged: false, focused: false, shown: false, idle: [], others: [] }
const listeners = new Set<() => void>()

/** What the window last said of this pane. */
export const panePlace = () => place

export const onPanePlace = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

/** Says something to the window. Elsewhere than in a pane there is nobody to hear it. */
export const tell = (message: FromPane) => {
  if (IN_PANE) post(window.parent, message)
}

/** Whether an element may take the focus by itself: in a pane, only while the user works in it. */
export const mayTakeFocus = () => !IN_PANE || place.focused

/** Whether the page is on the screen. The document of a hidden pane is not hidden. */
export const isInView = () => !document.hidden && (!IN_PANE || place.shown)

/** Listens to the window, and keeps what it says of the place. */
export const hearWindow = (heard: (message: Exclude<ToPane, { kind: 'place' }>) => void) =>
  hear(() => window.parent, readToPane, (message) => {
    if (message.kind !== 'place') return heard(message)
    const { kind: _, ...next } = message
    place = next
    listeners.forEach((listener) => listener())
  })
