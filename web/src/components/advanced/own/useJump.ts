// Which of the user's messages, or of a shell's commands, the visible text belongs to, and the
// way from one to the next.

import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from 'react'
import type { Terminal } from '@xterm/xterm'
import { fullPath, useFileLinks } from './fileLinks'
import { locateMessages } from './messages'
import type { Mark } from './messages'
import { trackShellMarks, type ShellMarks } from './shellMarks'
import { useConversation, type LoadConversation } from './useConversation'

/** How often the text is looked through at most, while output comes. */
const LOOK_MS = 300

export interface Jump {
  /** Whether there is anything to jump between, or may yet be: then the bar has its place. */
  isThere: boolean
  /** Where the messages stand on the scrollbar, each from 0 to 1. */
  ticks: number[]
  /** The message that the visible text belongs to, "" for none. */
  text: string
  canUp: boolean
  canDown: boolean
  /** To the message before or after, or with 0 to the start of the one shown. False if there
   *  is none to jump between, and a key is the program's. */
  go: (direction: -1 | 0 | 1) => boolean
}

/** What the terminal's own code needs of the jumps. It is there before the terminal is, and stays
 *  the same. */
export function useJumpWiring() {
  const [changed, setChanged] = useState(0)
  const go = useRef<((direction: -1 | 1) => boolean) | null>(null)
  const canGo = useRef<(() => boolean) | null>(null)
  const marks = useRef<ShellMarks | null>(null)
  const stable = useMemo(
    () => ({
      go,
      canGo,
      /** The jumps for the keys. */
      keys: {
        canGo: () => canGo.current?.() ?? false,
        go: (direction: -1 | 1): void => void go.current?.(direction),
      },
      list: () => marks.current?.list() ?? [],
      /** The marks of a shell in this terminal, until they are disposed of. */
      attach: (term: Terminal) => {
        marks.current = trackShellMarks(term, () => setChanged((count) => count + 1))
        return marks.current
      },
    }),
    [],
  )
  return { ...stable, changed }
}

export type JumpWiring = ReturnType<typeof useJumpWiring>

interface Options {
  wiring: JumpWiring
  /** Opens a file of the session in the editor, which makes its name a link. */
  files?: { folder: string; open: (path: string, line?: number) => void }
  xtermRef: RefObject<Terminal | null>
  /** The own view's terminal is there, for this address. */
  terminalKey: string | null
  /** The conversation, for an agent's session. Without it the shell's marks count. */
  load?: LoadConversation
  loadHistory: (then: () => void) => void
  /** If the terminal is being drawn anew, calls `then` once that is done and says true. */
  whenDrawn: (then: () => void) => boolean
  notify: (text: string) => void
}

export function useJump({ wiring, files, xtermRef, terminalKey, load, loadHistory, whenDrawn, notify }: Options): Jump {
  const { list: shellMarks, changed: marksChanged } = wiring
  useFileLinks(xtermRef, terminalKey, files && ((name) => files.open(fullPath(files.folder, name.path), name.line)))
  const { messages, hasOlder, loadOlder } = useConversation(terminalKey ? load : undefined)
  const [marks, setMarks] = useState<Mark[]>([])
  const [view, setView] = useState({ top: 0, atEnd: true, length: 0 })
  // Where a jump went. It counts until the reader scrolls: near the end a message cannot be at
  // the top.
  const jumped = useRef<{ row: number; top: number } | null>(null)
  const found = useRef(marks)

  const isAgent = Boolean(load)
  const find = useCallback(() => {
    const term = xtermRef.current
    if (!term) return []
    const buffer = term.buffer.active
    if (buffer.type !== 'normal') return []
    return isAgent ? locateMessages(buffer, buffer.baseY + buffer.cursorY, messages) : shellMarks()
  }, [xtermRef, isAgent, messages, shellMarks])

  const findRef = useRef(find)
  findRef.current = find

  const look = useCallback(() => {
    const next = findRef.current()
    found.current = next
    setMarks((old) => (old.length === next.length && old.every((mark, n) => mark.row === next[n].row && mark.text === next[n].text) ? old : next))
  }, [])

  useEffect(() => {
    const term = xtermRef.current
    if (!term || !terminalKey) return
    let timer: number | undefined
    const later = () => {
      timer ??= window.setTimeout(() => {
        timer = undefined
        look()
      }, LOOK_MS)
    }
    const place = () => {
      const buffer = term.buffer.active
      setView({ top: buffer.viewportY, atEnd: buffer.viewportY >= buffer.baseY, length: buffer.type === 'normal' ? buffer.length : 0 })
    }
    const subscriptions = [
      term.onWriteParsed(() => (later(), place())),
      term.onResize(later),
      term.buffer.onBufferChange(later),
      term.onScroll(place),
    ]
    place()
    later()
    return () => {
      window.clearTimeout(timer)
      subscriptions.forEach((subscription) => subscription.dispose())
    }
  }, [xtermRef, terminalKey, look])

  useEffect(look, [look, messages, marksChanged])

  const isJumped = jumped.current?.top === view.top
  let current = -1
  if (isJumped) current = marks.findIndex((mark) => mark.row === jumped.current!.row)
  else if (view.atEnd) current = marks.length - 1
  else current = marks.findLastIndex((mark) => mark.row <= view.top)

  // The reader is above all that is known: older messages say what this text belongs to.
  useEffect(() => {
    if (hasOlder && !view.atEnd && (marks.length === 0 || view.top < marks[0].row)) void loadOlder()
  }, [hasOlder, view, marks, loadOlder])
  // A long answer can fill all of the end of a conversation.
  useEffect(() => {
    if (hasOlder && messages.length === 0) void loadOlder()
  }, [hasOlder, messages, loadOlder])

  const scrollTo = (term: Terminal, row: number) => {
    term.scrollToLine(row)
    jumped.current = { row, top: term.buffer.active.viewportY }
    setView({ top: term.buffer.active.viewportY, atEnd: term.buffer.active.viewportY >= term.buffer.active.baseY, length: term.buffer.active.length })
  }

  // A jump that waits for older text, which comes with a later render.
  const pending = useRef<{ above: number } | null>(null)

  /** Whether there is anything to jump to, also in what is not loaded yet. */
  const canGo = () => xtermRef.current?.buffer.active.type === 'normal' && ((isAgent && messages.length > 0) || findRef.current().length > 0)

  const go = (direction: -1 | 0 | 1): boolean => {
    const term = xtermRef.current
    if (!term) return false
    // Half of the text would lead to another message, or to none: the jump waits.
    const hasSome = (isAgent && messages.length > 0) || marks.length > 0
    if (hasSome && whenDrawn(() => goRef.current(direction))) return true
    if (!canGo()) return false
    const all = findRef.current()
    found.current = all
    const top = term.buffer.active.viewportY
    const at = jumped.current?.top === top ? all.findIndex((mark) => mark.row === jumped.current!.row) : -1
    if (direction === 0) {
      if (all[current]) scrollTo(term, all[current].row)
    } else if (direction === 1) {
      const next = at >= 0 ? all[at + 1] : all.find((mark) => mark.row > top)
      if (next) scrollTo(term, next.row)
      else {
        jumped.current = null
        term.scrollToBottom()
      }
    } else {
      const before = at >= 0 ? all[at - 1] : all.findLast((mark) => mark.row < top)
      if (before) scrollTo(term, before.row)
      else {
        // The terminal may have only the end of its history yet.
        pending.current = { above: at >= 0 ? all.length - at : 0 }
        loadHistory(() => {
          look()
          window.setTimeout(retry, 0)
        })
      }
    }
    return true
  }

  const goRef = useRef(go)
  goRef.current = go

  const retry = () => {
    const term = xtermRef.current
    const wanted = pending.current
    if (!term || !wanted) return
    const all = findRef.current()
    // The one before the first that was known, counted from the end, which stays.
    const before = wanted.above > 0 ? all[all.length - wanted.above - 1] : all.findLast((mark) => mark.row < term.buffer.active.viewportY)
    if (before) {
      pending.current = null
      scrollTo(term, before.row)
      return
    }
    void loadOlder().then((more) => {
      if (more) return
      pending.current = null
      notify(isAgent ? 'This is the first message.' : 'This is the first command.')
    })
  }
  const retryRef = useRef(retry)
  retryRef.current = retry
  useEffect(() => {
    if (pending.current) retryRef.current()
  }, [messages])

  wiring.go.current = terminalKey ? go : null
  wiring.canGo.current = terminalKey ? canGo : null

  return {
    isThere: isAgent || marks.length > 0,
    ticks: view.length > 0 ? marks.filter((mark) => mark.row < view.length).map((mark) => mark.row / view.length) : [],
    text: marks[current]?.text ?? '',
    canUp: marks.length > 0,
    canDown: marks.length > 0 && !view.atEnd,
    go,
  }
}
