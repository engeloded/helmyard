import { useCallback, useRef, useState, useEffect } from 'react'
import { getChatCommands } from '@/api/client'
import type { ChatCommand } from '@/api/types'

const MAX_SHOWN = 50

/** The name being written where the caret is. Agents read "/" only at the start of a message. */
export function nameAt(text: string, caret: number): string | null {
  return /(?:^|\s)(\$[\w:-]*)$|^(\/[^\s/]*)$/.exec(text.slice(0, caret))?.slice(1).find(Boolean) ?? null
}

/** How soon to ask again while the agent's list is being read. */
const AGAIN_MS = 2000

/** The agent's commands, the same for the menu and for what is offered while the user writes. */
export interface Catalogue {
  /** null until they are here. */
  commands: ChatCommand[] | null
  failed: boolean
  /** There are more to come. */
  loading: boolean
  /** Asks for them, unless they are here or on their way. */
  load: () => void
}

export function useCatalogue(sessionId: string): Catalogue {
  const [commands, setCommands] = useState<ChatCommand[] | null>(null)
  const [failed, setFailed] = useState(false)
  const [loading, setLoading] = useState(false)
  const asked = useRef(false)
  const load = useCallback(() => {
    if (asked.current) return
    asked.current = true
    setFailed(false)
    getChatCommands(sessionId).then((offer) => {
      setCommands(offer.commands)
      setLoading(offer.loading ?? false)
      asked.current = !offer.loading
    }, () => {
      asked.current = false // the next one asks again
      setLoading(false)
      setFailed(true)
    })
  }, [sessionId])
  useEffect(() => {
    if (!loading) return
    const again = setInterval(load, AGAIN_MS)
    return () => clearInterval(again)
  }, [loading, load])
  return { commands, failed, loading, load }
}

/** The others are typed in full, or belong into Terminal. */
export const isOffered = (c: ChatCommand) => c.rule !== 'ask' && c.rule !== 'elsewhere' && c.rule !== 'terminal'

/** Chat has a list for what these do. Typed for the agent, they would choose for new sessions too. */
export const MODEL_COMMAND = /^\/(?:model|effort)(?:\s|$)/i

/** The commands that the written part can mean: the one it names, those that start with it, then
 *  the others. */
export function matching(commands: ChatCommand[], name: string): ChatCommand[] {
  const part = name.slice(1).toLowerCase()
  const at = (c: ChatCommand) => (c.name[0] === name[0] ? c.name.toLowerCase().indexOf(part, 1) : -1)
  const rank = (c: ChatCommand) => (c.name.toLowerCase() === name.toLowerCase() ? 0 : Math.min(at(c), 2))
  return commands.filter((c) => at(c) > 0).sort((a, b) => rank(a) - rank(b)).slice(0, MAX_SHOWN)
}

export interface Completion {
  /** What to show, empty when there is nothing to choose. */
  options: ChatCommand[]
  active: number
  move: (by: number) => void
  close: () => void
  /** The text and the caret with the command in the place of what was written. */
  complete: (command: ChatCommand) => { text: string; caret: number }
}

/** useCompletion offers the agent's commands for the name at the caret. They are asked for when
 *  the first name is written. */
export function useCompletion({ commands, load }: Catalogue, text: string, caret: number): Completion {
  const [closedFor, setClosedFor] = useState<string | null>(null)
  const [choice, setChoice] = useState({ name: '', at: 0 })
  const name = nameAt(text, caret)
  const wanted = name !== null

  useEffect(() => {
    if (wanted) load()
  }, [wanted, name, load])

  // Closed for this name, however it goes on.
  useEffect(() => {
    if (!wanted) setClosedFor(null)
  }, [wanted])

  const found = name !== null && closedFor === null ? matching((commands ?? []).filter(isOffered), name) : []
  const options = found.length === 1 && found[0].name === name ? [] : found
  const active = choice.name === name ? choice.at : 0
  return {
    options,
    active,
    move: (by) => setChoice({ name: name ?? '', at: (active + by + options.length) % options.length }),
    close: useCallback(() => setClosedFor(name), [name]),
    complete: (command) => {
      const before = text.slice(0, caret - (name?.length ?? 0)) + command.name + ' '
      return { text: before + text.slice(caret).replace(/^\S*\s?/, ''), caret: before.length }
    },
  }
}
