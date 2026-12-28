import { mayTakeFocus } from './workspace/pane'

/** An id nobody guesses or makes again. (randomUUID is missing on an address without https.) */
export const randomId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, '0')).join('')

/** Names this page for the daemon, until it is reloaded: attaching to a terminal again, it takes
 *  the place of its own earlier attach. It is not stored, since a duplicated tab copies what is. */
export const PAGE_ID = randomId()

// Opening the page was the first use.
let lastUsedAt = Date.now()

const noteUse = () => {
  lastUsedAt = Date.now()
}
for (const event of ['keydown', 'pointerdown', 'wheel']) {
  window.addEventListener(event, noteUse, { capture: true, passive: true })
}
window.addEventListener('focus', noteUse) // The window's own: an element's does not get here.
document.addEventListener('visibilitychange', () => {
  // Of the panes that come back with the window, the user uses one.
  if (!document.hidden && mayTakeFocus()) noteUse()
})

/** How long ago the user last did something in this page, or came back to it. */
export const msSinceUse = () => Math.max(0, Date.now() - lastUsedAt)
