import { describe, expect, it } from 'vitest'
import { locateMessages, userMessages } from '@/components/advanced/own/messages'
import { findFileNames, fullPath } from '@/components/advanced/own/fileLinks'
import { editorUrl, parseEditorSearch } from '@/lib/editor'
import type { ReadableBuffer } from '@/components/advanced/own/bufferAnchor'
import type { ChatEntry } from '@/api/types'

/** A buffer of one cell per character. A line that begins with "~" is the wrapped rest of the one before. */
const buffer = (...rows: string[]): ReadableBuffer => ({
  length: rows.length,
  getLine: (row) => {
    if (row < 0 || row >= rows.length) return undefined
    const isWrapped = rows[row].startsWith('~')
    const text = isWrapped ? rows[row].slice(1) : rows[row]
    return {
      isWrapped,
      length: 40,
      translateToString: (trim?: boolean) => (trim ? text.trimEnd() : text),
      getCell: (col: number) => ({ getChars: () => text[col] ?? '', getWidth: () => 1 }),
    }
  },
})

const messages = (...texts: string[]) => texts.map((text, n) => ({ id: String(n), text }))
const rows = (screen: ReadableBuffer, ...texts: string[]) => locateMessages(screen, -1, messages(...texts)).map((mark) => mark.row)

describe('locateMessages', () => {
  it('finds each message after the prompt sign of either agent, and a shell line', () => {
    const screen = buffer('❯ fix the bug', '', '● Done.', '', '› run the tests', '', '• Passed.', '', '! git status')
    expect(rows(screen, 'fix the bug', 'run the tests', '!git status')).toEqual([0, 4, 8])
  })

  it('reads a message over soft and hard wrapped lines and several paragraphs', () => {
    const screen = buffer('❯ please make the l', '~ogin page work on', '  a phone too', '', '  and say why', '', '● I will.')
    expect(rows(screen, 'please make the login page work on a phone too\n\nand say why')).toEqual([0])
  })

  it('does not take a look-alike line: quoted by the agent, or only its beginning', () => {
    const screen = buffer('❯ fix the bug', '', '● You asked:', '  ❯ fix the bug', '> fix the bug', '  fix the bug', 'fix the bug', '❯ fix the bug in the parser', '❯ fix the', '  bug today')
    expect(rows(screen, 'fix the bug')).toEqual([0])
  })

  it('leaves the input box out, by its rule or by the cursor in it', () => {
    expect(rows(buffer('❯ go on', '● Yes.', '──────────', '❯ go on', '──────────'), 'go on')).toEqual([0])
    expect(locateMessages(buffer('› go on', '• Yes.', '', '› go on'), 3, messages('go on')).map((mark) => mark.row)).toEqual([0])
  })

  it('pairs the same words said twice in their order', () => {
    const screen = buffer('❯ continue', '● a', '❯ stop', '● b', '❯ continue', '● c')
    expect(rows(screen, 'continue', 'stop', 'continue')).toEqual([0, 2, 4])
  })

  it('passes over a message that the terminal does not have, and one out of order', () => {
    const screen = buffer('❯ second', '● a', '❯ third', '● b', '❯ first')
    expect(rows(screen, 'first', 'second', 'third')).toEqual([0, 2])
  })

  it('knows a long message of which only the beginning is shown', () => {
    const long = 'word '.repeat(80)
    expect(rows(buffer(`❯ ${'word '.repeat(50)}`, '  … +3 lines'), long)).toEqual([0])
  })

  it('takes the line that the reply follows, not a look-alike printed later', () => {
    const entries = [
      { id: '1', kind: 'user', text: 'fix the bug' },
      { id: '2', kind: 'text', text: 'I will **run** the script first, then look at it.' },
      { id: '3', kind: 'text', text: 'Done.' },
    ] as ChatEntry[]
    const screen = buffer('❯ fix the bug', '', '● I will run the script first, then', '  look at it.', '', '● Bash(./say)', '❯ fix the bug', '', '● Done.')
    expect(locateMessages(screen, -1, userMessages(entries)).map((mark) => mark.row)).toEqual([0])
  })

  it('has the reply of a message also when it comes with a later page', () => {
    const first = userMessages([{ id: '1', kind: 'user', text: 'go' }] as ChatEntry[])
    const next = userMessages([{ id: '2', kind: 'text', text: 'Going.' }, { id: '3', kind: 'user', text: 'on' }] as ChatEntry[], first)
    expect(next).toEqual([{ id: '1', text: 'go', reply: 'Going.' }, { id: '3', text: 'on' }])
  })

  it('counts only what the user wrote', () => {
    const entries = [
      { id: '1', kind: 'user', text: 'mine' },
      { id: '2', kind: 'user', text: 'of another', from: 'helper' },
      { id: '3', kind: 'text', text: 'the agent' },
    ] as ChatEntry[]
    expect(userMessages(entries)).toEqual([{ id: '1', text: 'mine' }])
  })
})

describe('file names', () => {
  it('finds names with their line, and no version number or web address', () => {
    const found = findFileNames('see src/app.ts:12:3, ../go.mod and ./a-b/c.test.tsx. e.g. v1.2.3 https://example.com/x/y.js (README.md)')
    expect(found.map(({ path, line }) => [path, line])).toEqual([['src/app.ts', 12], ['../go.mod', undefined], ['./a-b/c.test.tsx', undefined], ['README.md', undefined]])
  })

  it('resolves a relative name from the folder', () => {
    expect(fullPath('/work/app', './src/../a.ts')).toBe('/work/app/a.ts')
    expect(fullPath('/work/app', '/etc/hosts.conf')).toBe('/etc/hosts.conf')
  })

  it('has the editor open the file at its line', () => {
    const url = new URL(editorUrl('/work', { file: '/work/a b#.ts', line: 7 }), 'http://x')
    expect(url.searchParams.get('folder')).toBe('/work')
    expect(JSON.parse(url.searchParams.get('payload')!)).toEqual([['openFile', `vscode-remote://${window.location.host}/work/a%20b%23.ts:7`], ['gotoLineMode', 'true']])
    expect(parseEditorSearch({ file: '/work/a.ts', line: 7 })).toMatchObject({ file: '/work/a.ts', line: 7 })
    expect(parseEditorSearch({ file: 'a.ts', line: 'x' })).toMatchObject({ file: undefined, line: undefined })
  })
})
