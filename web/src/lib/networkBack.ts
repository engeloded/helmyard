const BACK = 'sessionbay:back'

/** Tells what waits for a connection that there is one again, such as to the server of a session. */
export const tellBack = () => window.dispatchEvent(new Event(BACK))

/** Calls `then` when there may be a connection again: the browser's own, or that of a server. */
export function onBack(then: () => void): () => void {
  window.addEventListener('online', then)
  window.addEventListener(BACK, then)
  return () => {
    window.removeEventListener('online', then)
    window.removeEventListener(BACK, then)
  }
}
