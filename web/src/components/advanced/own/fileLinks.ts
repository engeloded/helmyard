// File names in the terminal's text, as links to the editor. Only names that end as files do, so
// that "e.g." or a version number is none. Web addresses are the web links addon's.

import { useEffect, useRef, type RefObject } from 'react'
import type { IDisposable, ILink, Terminal } from '@xterm/xterm'
import { readLines } from './bufferAnchor'

export interface FileName {
  /** Where it stands in the line. */
  at: number
  text: string
  path: string
  line?: number
}

const ENDINGS = 'tsx?|jsx?|mjs|cjs|go|py|rb|rs|java|kt|kts|swift|c|h|cc|cpp|hpp|cs|php|sh|bash|zsh|fish|ps1|lua|sql|md|mdx|txt|rst|json|jsonl|ya?ml|toml|ini|cfg|conf|env|xml|html?|css|scss|less|svg|vue|svelte|astro|proto|graphql|tf|lock|mod|sum|csv|log|diff|patch|ex|exs|erl|hs|ml|scala|clj|dart|r|zig|nim|gradle|properties|plist'
const NAME = new RegExp(`(?<![\\w@.+~/-])((?:\\.{0,2}/)?(?:[\\w.@+-]+/)*[\\w.@+-]*\\w\\.(?:${ENDINGS}))(?![\\w/-]|\\.\\w)(?::(\\d+)(?::\\d+)?)?`, 'g')

export function findFileNames(text: string): FileName[] {
  return Array.from(text.matchAll(NAME), (match) => ({
    at: match.index,
    text: match[0],
    path: match[1],
    line: match[2] ? Number(match[2]) : undefined,
  })).filter(({ at }) => !/\w+:\/\/\S*$/.test(text.slice(0, at)))
}

/** The path as the host has it, for a name that is relative to `folder`. */
export function fullPath(folder: string, path: string): string {
  const parts: string[] = []
  for (const part of (path.startsWith('/') ? path : `${folder}/${path}`).split('/')) {
    if (part === '..') parts.pop()
    else if (part && part !== '.') parts.push(part)
  }
  return `/${parts.join('/')}`
}

export function linkFileNames(term: Terminal, open: (name: FileName) => void): IDisposable {
  return term.registerLinkProvider({
    provideLinks: (y, done) => {
      const buffer = term.buffer.active
      // The line that has this row, over all the rows it wraps to.
      let first = y - 1
      while (first > 0 && buffer.getLine(first)?.isWrapped) first--
      let end = y
      while (buffer.getLine(end)?.isWrapped) end++
      const [line] = readLines({ length: end - first, getLine: (row) => buffer.getLine(first + row) })
      if (!line) return done(undefined)
      // The cell of each character, counted from 1.
      const cells: { x: number; y: number }[] = []
      for (let row = first; row < end; row++) {
        const cellsOfRow = buffer.getLine(row)!
        for (let col = 0; col < cellsOfRow.length; col++) {
          const cell = cellsOfRow.getCell(col)
          if (!cell || cell.getWidth() === 0) continue
          for (let n = 0; n < (cell.getChars().length || 1); n++) cells.push({ x: col + 1, y: row + 1 })
        }
      }
      const links: ILink[] = findFileNames(line.text).flatMap((name) => {
        const start = cells[name.at]
        const last = cells[name.at + name.text.length - 1]
        if (!start || !last) return []
        return {
          text: name.text,
          range: { start, end: last },
          // A drag over a name marks it and opens nothing.
          activate: () => {
            if (!term.hasSelection()) open(name)
          },
        }
      })
      done(links)
    },
  })
}

/** Keeps the names of the own view's terminal of that address linked, while there is `open`. The
 *  terminal is to be there already: call it after the effect that makes it. */
export function useFileLinks(xtermRef: RefObject<Terminal | null>, terminalKey: string | null, open?: (name: FileName) => void) {
  const openRef = useRef(open)
  openRef.current = open
  const isOn = Boolean(open)
  useEffect(() => {
    const term = xtermRef.current
    if (!term || !terminalKey || !isOn) return
    const links = linkFileNames(term, (name) => openRef.current?.(name))
    return () => links.dispose()
  }, [xtermRef, terminalKey, isOn])
}
