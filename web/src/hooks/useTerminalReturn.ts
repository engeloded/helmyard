import { useEffect, useRef } from 'react'
import { checkTerminal } from '../api/client'

/**
 * Calls back when an ended session has a terminal again, as after a resume from elsewhere. With
 * each new live view a visible page asks for the terminal, which costs far less than the row.
 */
export function useTerminalReturn(sessionId: string, hasEnded: boolean, viewedAt: string | undefined, onReturn: () => void): void {
  const askingRef = useRef(false)
  const onReturnRef = useRef(onReturn)
  useEffect(() => {
    onReturnRef.current = onReturn
  }, [onReturn])
  useEffect(() => {
    if (!hasEnded || document.hidden || askingRef.current) return
    askingRef.current = true
    checkTerminal(sessionId)
      .then(() => onReturnRef.current())
      .catch((error: unknown) => console.debug('The session still has no terminal:', error))
      .finally(() => {
        askingRef.current = false
      })
  }, [sessionId, hasEnded, viewedAt])
}
