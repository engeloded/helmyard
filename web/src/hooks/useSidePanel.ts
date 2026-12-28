import { useState } from 'react'
import { useRoom } from '@/lib/sidebar'

/** From here on the panel stands beside the session, and below it covers the session. */
const BESIDE = { alone: 1024, beside: 992 }

/** useSidePanel holds whether the panel of a session is open. It starts closed, and opens for
 *  `sessionId` only when the user asks for it. A panel opened beside the session does not turn into
 *  one over it when the window narrows. */
export function useSidePanel(sessionId: string, touch: boolean) {
  const beside = useRoom(BESIDE) && !touch
  const [opened, setOpened] = useState<{ id: string; beside: boolean } | null>(null)
  const isOpen = opened?.id === sessionId && opened.beside === beside
  const setOpen = (open: boolean) => setOpened(open ? { id: sessionId, beside } : null)
  return { beside, isOpen, setOpen }
}
