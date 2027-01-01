// The user's messages of a session, from the conversation that Chat reads: its end, then what is
// added, and older pages when they are asked for.

import { useCallback, useEffect, useRef, useState } from 'react'
import { APIError, type ChatPage } from '@/api/types'
import { userMessages, type Message } from './messages'

export type LoadConversation = (cursor?: { before: string } | { after: string }) => Promise<ChatPage>

const FOLLOW_MS = 3000
/** So many pages without a message of the user are read at once, at most. */
const EMPTY_PAGES = 20

interface Read {
  messages: Message[]
  /** The cursor of what is before them, undefined at the start. */
  older?: string
}

const NOTHING: Read = { messages: [] }

export function useConversation(load?: LoadConversation) {
  const [read, setRead] = useState<Read>(NOTHING)
  const loadRef = useRef(load)
  loadRef.current = load
  const ref = useRef(read)
  ref.current = read
  // Counts the conversations: a page belongs to the one it was read for.
  const generation = useRef(0)
  const isReading = useRef(false)
  const isThere = Boolean(load)

  useEffect(() => {
    if (!isThere) return
    const count = generation
    let isOver = false
    let timer: number | undefined
    let newer: string | undefined
    const follow = async () => {
      let wait = FOLLOW_MS
      if (document.visibilityState === 'visible') {
        try {
          const page = await loadRef.current!(newer ? { after: newer } : undefined)
          if (isOver) return
          const messages = userMessages(page.entries)
          if (!newer) {
            generation.current++
            setRead({ messages, older: page.older })
          } else if (messages.length > 0) {
            setRead((old) => ({ ...old, messages: [...old.messages, ...messages.filter((message) => !old.messages.some(({ id }) => id === message.id))] }))
          }
          if (page.more && page.newer !== newer) wait = 0
          newer = page.newer
        } catch (error) {
          if (isOver) return
          const reason = error instanceof APIError ? error.body.reason : undefined
          // Another conversation, or none now: it is read anew.
          if (reason === 'start_again' || reason === 'no_conversation') {
            newer = undefined
            generation.current++
            setRead((old) => (old.messages.length || old.older ? NOTHING : old))
          }
        }
      }
      timer = window.setTimeout(() => void follow(), wait)
    }
    void follow()
    return () => {
      isOver = true
      window.clearTimeout(timer)
      count.current++
      setRead(NOTHING)
    }
  }, [isThere])

  /** Reads what came before. False if there is nothing of the user's to get. */
  const loadOlder = useCallback(async () => {
    let before = ref.current.older
    if (!before || isReading.current) return false
    isReading.current = true
    const from = generation.current
    try {
      let messages: Message[] = []
      for (let pages = 0; before && messages.length === 0 && pages < EMPTY_PAGES; pages++) {
        const page: ChatPage = await loadRef.current!({ before })
        if (generation.current !== from) return false
        messages = userMessages(page.entries)
        before = page.older
      }
      setRead((old) => ({ messages: [...messages, ...old.messages], older: before }))
      return messages.length > 0
    } catch {
      // Read again when it is asked for again.
      return false
    } finally {
      isReading.current = false
    }
  }, [])

  return { messages: read.messages, hasOlder: Boolean(read.older), loadOlder }
}
