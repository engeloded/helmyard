import { useEffect, useState } from 'react'

const POLL_MS = 3000

/** usePolled is what `read` gave last, null before that. While something is `live` it is read again
 *  and again, as long as the page is in sight. */
export function usePolled<T>(read: () => Promise<T>, active: boolean, live: boolean): T | null {
  const [known, setKnown] = useState<T | null>(null)
  useEffect(() => {
    if (!active) return
    let closed = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const poll = async () => {
      if (document.visibilityState === 'visible') {
        try {
          const next = await read()
          if (!closed) setKnown((shown) => (JSON.stringify(shown) === JSON.stringify(next) ? shown : next))
        } catch (error) {
          // All stays as it was. The line about the conversation says when nothing comes.
          console.debug('Not read:', error)
        }
      }
      if (!closed && live) timer = setTimeout(() => void poll(), POLL_MS)
    }
    void poll()
    return () => {
      closed = true
      clearTimeout(timer)
    }
  }, [read, active, live])
  return known
}
