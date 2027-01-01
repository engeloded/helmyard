import { useCallback, useEffect, useState } from 'react'
import { isElsewhere } from '@/hooks/usePane'
import { sessionHref } from '@/lib/workspace/address'
import { openPageAt } from '@/lib/workspace/ask'
import { IN_PANE } from '@/lib/workspace/pane'

export type SessionView = 'chat' | 'terminal'

/** The view that an address asks for. Other pages have a `view` of their own there. */
export const sessionViewIn = (asked?: string): SessionView | undefined => (asked === 'chat' || asked === 'terminal' ? asked : undefined)

const KEY = 'sessionbay-session-views'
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

function rememberView(sessionId: string, chosen: SessionView) {
  const others = storedViews().filter(([id]) => id !== sessionId)
  try {
    window.localStorage.setItem(KEY, JSON.stringify([...others, [sessionId, chosen]].slice(-MAX_REMEMBERED)))
  } catch {
    // Without storage the choice holds for this visit.
  }
}

interface ViewOf {
  sessionId: string
  /** The session is read, and whether it has a conversation. */
  isKnown: boolean
  canChat: boolean
  /** The view in the address. */
  asked?: SessionView
  /** Puts a view into the address in place of the one there, or takes it out. */
  setAsked: (view?: SessionView) => void
}

/** In a pane the view is always in the address, so that the window knows it and a reload keeps it: two
 *  panes may show the two views of one session. */
function usePaneView({ sessionId, isKnown, canChat, asked, setAsked }: ViewOf): SessionViewState {
  const view = canChat ? (asked ?? storedView(sessionId) ?? 'chat') : 'terminal'
  useEffect(() => {
    if (isKnown && asked !== view) setAsked(view)
  }, [isKnown, asked, view, setAsked])
  const show = useCallback(
    (chosen: SessionView) => {
      // The window goes to the pane that has it.
      if (isElsewhere(sessionId, chosen)) return openPageAt({ href: sessionHref(sessionId, chosen), place: 'here' })
      setAsked(chosen)
    },
    [sessionId, setAsked],
  )
  const choose = useCallback(
    (chosen: SessionView) => {
      rememberView(sessionId, chosen)
      show(chosen)
    },
    [sessionId, show],
  )
  return { view, choose, openTerminal: useCallback(() => show('terminal'), [show]) }
}

/**
 * usePageView is how to look at a session: as the user last chose in this browser, else as
 * Chat, from the start of the session on. An alert about a question is about Chat, whatever the
 * user chose: such a view in the address holds for the visit, and is then taken out of the address.
 */
function usePageView({ sessionId, canChat, asked, setAsked }: ViewOf): SessionViewState {
  const [visit, setVisit] = useState<{ id: string; view: SessionView }>(() => ({ id: sessionId, view: storedView(sessionId) ?? 'chat' }))
  const held = visit.id === sessionId ? visit.view : (storedView(sessionId) ?? 'chat')
  const view = asked ?? held

  useEffect(() => {
    if (!asked) return
    setVisit({ id: sessionId, view: asked })
    setAsked()
  }, [sessionId, asked, setAsked])

  const choose = useCallback(
    (chosen: SessionView) => {
      rememberView(sessionId, chosen)
      setVisit({ id: sessionId, view: chosen })
    },
    [sessionId],
  )
  const openTerminal = useCallback(() => setVisit({ id: sessionId, view: 'terminal' }), [sessionId])
  return { view: canChat ? view : 'terminal', choose, openTerminal }
}

export const useSessionView = IN_PANE ? usePaneView : usePageView
