import { useState } from 'react'
import { useMediaQuery } from '@/lib/useMediaQuery'

const KEY = 'helmyard-side-panel'
/** From here on the panel stands beside the session, and below it covers the session. */
const BESIDE = '(min-width: 1024px)'
/** From here on there is room for it from the start. */
const ROOMY = '(min-width: 1280px)'

function remembered(): boolean | null {
  try {
    const kept = localStorage.getItem(KEY)
    return kept === null ? null : kept === 'open'
  } catch {
    return null // a browser can refuse its storage
  }
}

function remember(open: boolean) {
  try {
    localStorage.setItem(KEY, open ? 'open' : 'closed')
  } catch {
    // It holds for this page then.
  }
}

/** useSidePanel holds whether the panel of a session is open. Beside a session it stays as the user
 *  left it; over one, on a touch screen or a narrow window, it is open for `sessionId` only. */
export function useSidePanel(sessionId: string, touch: boolean) {
  const beside = useMediaQuery(BESIDE) && !touch
  const roomy = useMediaQuery(ROOMY)
  const [kept, setKept] = useState(remembered)
  const [overId, setOverId] = useState<string | null>(null)
  const isOpen = beside ? (kept ?? roomy) : overId === sessionId
  const setOpen = (open: boolean) => {
    if (!beside) return setOverId(open ? sessionId : null)
    setKept(open)
    remember(open)
  }
  return { beside, isOpen, setOpen }
}
