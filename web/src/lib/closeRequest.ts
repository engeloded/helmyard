import { useEffect, useRef, useState } from 'react'

/** Chrome's CloseWatcher, which the types of the browser do not know yet. */
interface Watcher {
  onclose: (() => void) | null
  destroy: () => void
}

/** Only Android has a Back that asks a page to close something. Elsewhere the request is Escape,
 *  which has its own meaning on every page. */
const watcherOf = () => (/Android/.test(navigator.userAgent) ? (window as unknown as { CloseWatcher?: new () => Watcher }).CloseWatcher : undefined)

/** While `open`, the Back button or gesture of an Android phone calls `close`, and the history
 *  stays as it is. It needs no tap beforehand. */
export function useCloseRequest(open: boolean, close: () => void) {
  const latest = useRef(close)
  latest.current = close
  // A watcher serves once.
  const [served, setServed] = useState(0)
  useEffect(() => {
    const CloseWatcher = watcherOf()
    if (!open || !CloseWatcher) return
    const watcher = new CloseWatcher()
    watcher.onclose = () => {
      setServed((times) => times + 1)
      latest.current()
    }
    return () => watcher.destroy()
  }, [open, served])
}
