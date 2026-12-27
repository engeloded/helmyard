import { useState } from 'react'
import { useRoom } from '@/lib/sidebar'

const KEY = 'helmyard-side-panel'
/** From here on the panel stands beside the session, and below it covers the session. */
const BESIDE = { alone: 1024, beside: 992 }
/** From here on there is room for it from the start. */
const ROOMY = { alone: 1280, beside: 1120 }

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
  const beside = useRoom(BESIDE) && !touch
  const roomy = useRoom(ROOMY)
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
