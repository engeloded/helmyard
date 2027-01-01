// Where the user's messages stand in the terminal's text. The messages are those of the
// conversation file, never a sign in the text. An agent shows each one after its prompt sign at
// the very start of a line; what it writes itself, quotes too, is indented or begins with another
// sign. The input box has that sign as well, so the line in it does not count.

import type { ChatEntry } from '@/api/types'
import type { ReadableBuffer } from './bufferAnchor'

export interface Message {
  id: string
  text: string
}

export interface Mark {
  row: number
  text: string
}

const PROMPTS = new Set(['❯', '›', '!'])
/** A line drawn across, as over the input box of Claude Code. */
const RULE = /^[╭╰]?[─━╌▔▁]{8,}/
/** What an agent puts under a message of its own: a result, not more of the message. */
const RESULT = /^\s*[⎿└]/
/** Of a longer message the agent may show the beginning only. */
const LONG = 200

const bare = (text: string) => text.replace(/\s+/g, '')

/** The messages of the user, without what others wrote into the session. */
export const userMessages = (entries: ChatEntry[]): Message[] =>
  entries.flatMap((entry) => (entry.kind === 'user' && !entry.from && bare(entry.text ?? '') ? [{ id: entry.id, text: entry.text! }] : []))

interface Candidate {
  row: number
  /** Its text up to each place where a message could end: before a blank line, and at its end. */
  ends: string[]
}

function candidates(buffer: ReadableBuffer, cursorRow: number): Candidate[] {
  const found: Candidate[] = []
  for (let row = 0; row < buffer.length; row++) {
    const line = buffer.getLine(row)
    if (!line || line.isWrapped) continue
    const sign = line.getCell(0)?.getChars() ?? ''
    if (!PROMPTS.has(sign) || (line.getCell(1)?.getChars() || ' ') !== ' ') continue
    if (RULE.test(buffer.getLine(row - 1)?.translateToString(true) ?? '')) continue
    let text = bare(line.translateToString(true).slice(1))
    const ends: string[] = []
    let end = row + 1
    let isBlank = false
    for (; end < buffer.length; end++) {
      const next = buffer.getLine(end)
      if (!next) break
      const said = next.translateToString(true)
      if (!next.isWrapped) {
        if (!said.trim()) {
          if (!isBlank) ends.push(text)
          isBlank = true
          continue
        }
        if (!said.startsWith('  ') || RESULT.test(said)) break
      }
      isBlank = false
      text += bare(said)
    }
    if (cursorRow >= row && cursorRow < end && !isBlank) continue
    if (!isBlank) ends.push(text)
    found.push({ row, ends })
  }
  return found
}

function shows({ ends }: Candidate, wanted: string): boolean {
  if (ends.includes(wanted)) return true
  return wanted.length > LONG && ends[ends.length - 1].startsWith(wanted.slice(0, LONG))
}

/** The rows of the messages that are there, oldest first. Both come in the order of time, so as
 *  many as possible are paired in that order, each with the latest line that fits: a line that
 *  only looks like one, out of that order, is not taken. */
export function locateMessages(buffer: ReadableBuffer, cursorRow: number, messages: Message[]): Mark[] {
  if (messages.length === 0) return []
  const lines = candidates(buffer, cursorRow)
  const wanted = messages.map(({ text }) => bare(text).replace(/^!/, ''))
  const fits = wanted.map((text) => lines.map((line) => shows(line, text)))
  // most[i][j]: how many of the first i messages and the first j lines pair.
  const most = [new Uint32Array(lines.length + 1)]
  for (let i = 1; i <= wanted.length; i++) {
    const row = new Uint32Array(lines.length + 1)
    for (let j = 1; j <= lines.length; j++) {
      row[j] = Math.max(most[i - 1][j], row[j - 1], fits[i - 1][j - 1] ? most[i - 1][j - 1] + 1 : 0)
    }
    most.push(row)
  }
  const marks: Mark[] = []
  for (let i = wanted.length, j = lines.length; i > 0 && j > 0; ) {
    if (fits[i - 1][j - 1] && most[i][j] === most[i - 1][j - 1] + 1) {
      marks.push({ row: lines[j - 1].row, text: messages[i - 1].text })
      i--
      j--
    } else if (most[i][j - 1] === most[i][j]) j--
    else i--
  }
  return marks.reverse()
}
