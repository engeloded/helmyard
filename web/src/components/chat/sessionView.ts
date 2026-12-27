import { useCallback, useEffect, useState } from 'react'

export type SessionView = 'chat' | 'terminal'

const KEY = 'helmyard-session-views'
const MAX_REMEMBERED = 200

function storedViews(): [string, SessionView][] {
  try {
    const stored: unknown = JSON.parse(window.localStorage.getItem(KEY) ?? '[]')
    return Array.isArray(stored) ? stored.filter((v) => Array.isArray(v) && (v[1] === 'chat' || v[1] === 'terminal')) : []
  } catch {
    return []
  }
}

const storedView = (sessionId: string) => storedViews().find(([id]) => id === sessionId)?.[1] ?? null

export interface SessionViewState {
  view: SessionView
  /** The user chooses how to look at this session, now and later. */
  choose: (view: SessionView) => void
  /** Shows the terminal for this visit. */
  openTerminal: () => void
}

/**
 * useSessionView is how to look at a session: as the user last chose in this browser, else as
 * Chat, from the start of the session on. An alert about a question is about Chat, whatever the
 * user chose: linked says that one led here, and followed is called when the visit has it.
 */
export function useSessionView(sessionId: string, canChat: boolean, linked: boolean, followed: () => void): SessionViewState {
  const [visit, setVisit] = useState<{ id: string; view: SessionView }>(() => ({ id: sessionId, view: storedView(sessionId) ?? 'chat' }))
  const held = visit.id === sessionId ? visit.view : (storedView(sessionId) ?? 'chat')
  const view = linked ? 'chat' : held

  useEffect(() => {
    if (!linked) return
    setVisit({ id: sessionId, view: 'chat' })
    followed()
  }, [sessionId, linked, followed])

  const choose = useCallback(
    (chosen: SessionView) => {
      const others = storedViews().filter(([id]) => id !== sessionId)
      try {
        window.localStorage.setItem(KEY, JSON.stringify([...others, [sessionId, chosen]].slice(-MAX_REMEMBERED)))
      } catch {
        // Without storage the choice holds for this visit.
      }
      setVisit({ id: sessionId, view: chosen })
    },
    [sessionId],
  )
  const openTerminal = useCallback(() => setVisit({ id: sessionId, view: 'terminal' }), [sessionId])
  return { view: canChat ? view : 'terminal', choose, openTerminal }
}
