import { useCallback, useEffect, useReducer, useRef, type RefObject } from 'react'
import { getChat } from '@/api/client'
import { APIError, type ChatPage } from '@/api/types'
import { onBack } from '@/lib/networkBack'
import { errorMessage } from '@/lib/errorMessage'
import { addNewer, addOlder, openAt, openWindow, promptCursor, turnRuns, type ChatWindow, type Reader } from './chatWindow'
import { withDraft } from './chatDraft'

const FOLLOW_MS = 1000
/** While a message is being written. */
const WRITING_MS = 400
const RETRY_MAX_MS = 10_000
/** How often to look whether a conversation has started. */
const NONE_MS = 2000
/** Lines that hold nothing to show can fill whole pages. After so many the user decides. */
const EMPTY_PAGES = 5

interface State {
  window: ChatWindow | null
  /** Why the last read failed, while the page tries again. */
  problem: string | null
  loadingOlder: boolean
  /** Why there is no conversation to read. One can still start. */
  none: string | null
}

const EMPTY: State = { window: null, problem: null, loadingOlder: false, none: null }

type Action =
  | { type: 'opened'; page: ChatPage }
  // `from` is the cursor it was read from. The page may have moved on meanwhile.
  | { type: 'older'; from: string; page: ChatPage; reader: Reader | null }
  | { type: 'newer'; from: string; page: ChatPage; reader: Reader | null; keepFollowing?: boolean }
  | { type: 'jumped'; from: ChatWindow; cursor: string; page: ChatPage }
  | { type: 'none'; reason: string }
  | { type: 'loading-older'; loading: boolean }
  | { type: 'failed'; problem: string }

function reduce(state: State, action: Action): State {
  switch (action.type) {
    case 'opened':
      return { ...EMPTY, window: withDraft(openWindow(action.page), action.page.draft) }
    case 'none':
      return state.none === action.reason && !state.problem ? state : { ...EMPTY, none: action.reason }
    case 'older':
      if (action.from !== state.window?.older) return state
      return { ...state, window: addOlder(state.window, action.page, action.reader), problem: null }
    case 'newer':
      if (action.from !== state.window?.newer) return state
      if (bringsNothing(state.window, action.page)) return state.problem ? { ...state, problem: null } : state
      return { ...state, window: withDraft(addNewer(state.window, action.page, action.reader, action.keepFollowing), action.page.draft), problem: null }
    case 'jumped':
      if (action.from.conversation !== state.window?.conversation) return state
      return { ...state, window: withDraft(openAt(state.window, action.cursor, action.page), action.page.draft), problem: null }
    case 'loading-older':
      return { ...state, loadingOlder: action.loading }
    case 'failed':
      return { ...state, problem: action.problem }
  }
}

const queueChanged = (page: ChatPage, { queued }: ChatWindow) => page.queued !== undefined && page.queued.map((q) => q.text).join('\0') !== queued?.join('\0')

const bringsNothing = (window: ChatWindow, page: ChatPage) =>
  page.entries.length === 0 &&
  !queueChanged(page, window) &&
  page.newer === window.newer &&
  !page.turn &&
  page.idle_since === window.idleSince &&
  page.started === window.started &&
  JSON.stringify(page.reported) === JSON.stringify(window.reported) &&
  page.draft?.id === window.draft?.id &&
  page.draft?.text === window.draft?.text &&
  window.atEnd

const reasonOf = (error: unknown) => (error instanceof APIError ? error.body.reason : undefined)

export interface Chat extends State {
  loadOlder: () => void
  /** Reads on from the last entry, when the end was let go. */
  loadNewer: () => void
  toLatest: () => void
  /** Opens the conversation at a message that the page does not hold. */
  openAtMessage: (id: string) => Promise<boolean>
  /** The user went elsewhere: a message that is still being opened stays closed. */
  stayHere: () => void
  /** Reads what is new now, without waiting for the next time. */
  refresh: () => void
}

/**
 * useChat reads a session's conversation: first its end, then what is added, once a second while
 * the page is in sight. The hook belongs to one session: give the component its id as key.
 * `reader` holds what the user reads, which is never let go. A session that is not `live` has no
 * agent that keeps messages. With `agent` it is the conversation of that subagent.
 */
export function useChat(sessionId: string, reader: RefObject<Reader | null>, live: boolean, agent = ''): Chat {
  const [state, dispatch] = useReducer(reduce, EMPTY)
  const latest = useRef({ window: state.window, live })
  latest.current = { window: state.window, live }
  const older = useRef(false)
  const wake = useRef<(fresh?: boolean) => void>(() => {})

  useEffect(() => {
    let closed = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let busy = false
    let again: { fresh: boolean } | null = null
    let retryMs = FOLLOW_MS

    const step = async (fresh = false) => {
      clearTimeout(timer)
      if (closed) return
      if (busy) {
        again = { fresh: fresh || (again?.fresh ?? false) }
        return
      }
      if (document.visibilityState === 'hidden') return // coming back wakes it
      const { window, live } = latest.current
      if (window && !fresh && !window.atEnd) return // the user reads further up
      busy = true
      const cursor = fresh || !window ? null : window.newer // null reads the end
      let wait = FOLLOW_MS
      try {
        // Only an agent that works has a queue, and asking for it costs a look at its screen.
        const queue = live && (!window || cursor === null || turnRuns(window) || window.queued?.length !== 0)
        const page = await getChat(sessionId, cursor === null ? undefined : { after: cursor }, queue, agent)
        if (closed) return
        dispatch(cursor === null ? { type: 'opened', page } : { type: 'newer', from: cursor, page, reader: reader.current, keepFollowing: true })
        retryMs = FOLLOW_MS
        if (page.draft) wait = WRITING_MS
        if (page.more && page.newer && page.newer !== cursor) wait = 0
      } catch (error) {
        if (closed) return
        const reason = reasonOf(error)
        if (reason === 'no_conversation') {
          dispatch({ type: 'none', reason: errorMessage(error) })
          wait = NONE_MS
        } else if (reason === 'start_again' && cursor !== null) {
          again = { fresh: true }
        } else {
          dispatch({ type: 'failed', problem: errorMessage(error) })
          retryMs = Math.min(retryMs * 2, RETRY_MAX_MS)
          wait = retryMs
        }
      } finally {
        busy = false
      }
      const next = again
      again = null
      timer = setTimeout(() => void step(next?.fresh), next ? 0 : wait)
    }

    wake.current = (fresh) => void step(fresh)
    const onVisible = () => {
      if (document.visibilityState === 'visible') void step()
    }
    const onOnline = () => void step()
    document.addEventListener('visibilitychange', onVisible)
    const stopHearing = onBack(onOnline)
    void step()
    return () => {
      closed = true
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', onVisible)
      stopHearing()
    }
  }, [sessionId, reader, agent])

  const loadOlder = useCallback(async () => {
    let before = latest.current.window?.older
    if (!before || older.current) return
    older.current = true
    dispatch({ type: 'loading-older', loading: true })
    try {
      for (let pages = 0; before && pages < EMPTY_PAGES; pages++) {
        const page: ChatPage = await getChat(sessionId, { before }, false, agent)
        dispatch({ type: 'older', from: before, page, reader: reader.current })
        if (page.entries.some((e) => e.kind !== 'tool' || e.tool)) break
        before = page.older
      }
    } catch (error) {
      if (reasonOf(error) === 'start_again') wake.current(true)
      else dispatch({ type: 'failed', problem: errorMessage(error) })
    } finally {
      older.current = false
      dispatch({ type: 'loading-older', loading: false })
    }
  }, [sessionId, reader, agent])

  const newer = useRef(false)
  const loadNewer = useCallback(async () => {
    const { window } = latest.current
    if (!window || window.atEnd || newer.current) return
    newer.current = true
    try {
      const page = await getChat(sessionId, { after: window.newer }, false, agent)
      dispatch({ type: 'newer', from: window.newer, page, reader: reader.current })
      if (!page.more) setTimeout(() => wake.current(), FOLLOW_MS)
    } catch (error) {
      if (reasonOf(error) === 'start_again') wake.current(true)
      else dispatch({ type: 'failed', problem: errorMessage(error) })
    } finally {
      newer.current = false
    }
  }, [sessionId, reader, agent])

  const jumps = useRef(0)
  const stayHere = useCallback(() => void jumps.current++, [])
  const openAtMessage = useCallback(async (id: string) => {
    const { window } = latest.current
    if (!window) return false
    const jump = ++jumps.current
    const cursor = promptCursor(window, id)
    try {
      const page = await getChat(sessionId, { after: cursor }, false, agent)
      if (jump !== jumps.current) return false
      dispatch({ type: 'jumped', from: window, cursor, page })
      return true
    } catch (error) {
      if (reasonOf(error) === 'start_again') wake.current(true)
      else if (jump === jumps.current) dispatch({ type: 'failed', problem: errorMessage(error) })
      return false
    }
  }, [sessionId, agent])

  const toLatest = useCallback(() => wake.current(true), [])
  const refresh = useCallback(() => wake.current(), [])
  return { ...state, loadOlder, loadNewer, toLatest, openAtMessage, stayHere, refresh }
}
