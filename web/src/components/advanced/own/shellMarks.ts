// The commands of a shell that marks them with OSC 133: A before the prompt, C when the command
// runs. A snapshot does not carry the marks, so across one each is found again by its line.

import type { IMarker, Terminal } from '@xterm/xterm'
import { anchorAt, locate, readLines } from './bufferAnchor'
import type { Mark } from './messages'

const MOST = 200

export interface ShellMarks {
  list: () => Mark[]
  /** Call before the terminal is drawn anew; what it returns, after. */
  keep: () => () => void
  dispose: () => void
}

export function trackShellMarks(term: Terminal, onChange: () => void): ShellMarks {
  let marks: IMarker[] = []
  let prompt: IMarker | undefined

  const here = () => term.registerMarker(0)
  const handler = term.parser.registerOscHandler(133, (data) => {
    if (term.buffer.active.type !== 'normal') return false
    if (data.startsWith('A')) prompt = here()
    else if (data.startsWith('C')) {
      const mark = prompt && !prompt.isDisposed && prompt.line >= 0 ? prompt : here()
      prompt = undefined
      if (mark) marks = [...marks.filter((each) => !each.isDisposed).slice(1 - MOST), mark]
      onChange()
    }
    return false
  })

  const there = () => marks.filter((mark) => !mark.isDisposed && mark.line >= 0)

  return {
    list: () =>
      there().map((mark) => ({ row: mark.line, text: term.buffer.active.getLine(mark.line)?.translateToString(true).trim() ?? '' })),
    keep: () => {
      if (there().length === 0) return () => {}
      const lines = readLines(term.buffer.normal)
      const anchors = there().map((mark) => anchorAt(lines, { row: mark.line, col: 0 }))
      return () => {
        const after = readLines(term.buffer.normal)
        const cursor = term.buffer.normal.baseY + term.buffer.normal.cursorY
        marks = anchors.flatMap((anchor) => {
          const at = locate(after, anchor)
          return (at && term.registerMarker(at.row - cursor)) || []
        })
        onChange()
      }
    },
    dispose: () => handler.dispose(),
  }
}
