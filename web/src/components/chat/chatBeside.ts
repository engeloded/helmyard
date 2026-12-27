import { useEffect, useState } from 'react'
import { getChatBeside } from '@/api/client'
import type { ChatBeside } from '@/api/types'

const BESIDE_MS = 3000
/** The words of Claude Code's own pane. The daemon knows a comment on a plan by them. */
const ON_PLAN = 'On the plan: '
const MAX_QUOTE = 200

export type BesideFile = ChatBeside & { name: string; title: string; text: string }

/** useBeside is the file that the agent has put beside the conversation, as it is now, null
 *  without one. That of an agent that does not run is read once. */
export function useBeside(sessionId: string, active: boolean, live: boolean): BesideFile | null {
  const [file, setFile] = useState<BesideFile | null>(null)
  useEffect(() => {
    if (!active) {
      setFile(null)
      return
    }
    let closed = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let shown: BesideFile | null = null
    const read = async () => {
      const next = await getChatBeside(sessionId, shown?.version ?? '')
      if (closed) return
      const now: BesideFile | null = next.version ? { ...next, name: next.name ?? '', title: next.title ?? '', text: next.text ?? shown?.text ?? '' } : null
      if (now?.version === shown?.version && now?.waiting === shown?.waiting) return
      shown = now
      setFile(now)
    }
    const poll = async () => {
      if (document.visibilityState === 'visible') {
        // What was read before stays. The line about the conversation says when nothing comes.
        await read().catch((error) => console.debug('The file beside the conversation was not read:', error))
      }
      if (!closed && live) timer = setTimeout(() => void poll(), BESIDE_MS)
    }
    void poll()
    return () => {
      closed = true
      clearTimeout(timer)
    }
  }, [sessionId, active, live])
  return file
}

/** commentOn is the user's comment on a file, or on one place in it, as a message for the agent. It
 *  never begins with the user's words: a "/" or a "!" there would make a command of them. */
export function commentOn({ name, plan, waiting }: BesideFile, words: string, quote: string): string {
  const said = `${plan ? ON_PLAN : `On ${name}: `}${words.trim()}`
  if (!plan) return quote ? `${said}\n\nThis is about “${quote}”.` : said
  return `${said}\n\nThis is about ${quote ? `“${quote}” in ` : ''}${name}.${waiting ? " Don't start the plan yet." : ''}`
}

/** quoteOf is what a place in the text says, in one line, as far as it names the place. */
export function quoteOf(text: string): string {
  const line = text.replace(/\s+/g, ' ').trim()
  return line.length > MAX_QUOTE ? `${line.slice(0, MAX_QUOTE).trimEnd()}…` : line
}
