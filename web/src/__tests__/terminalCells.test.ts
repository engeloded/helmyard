import { Terminal } from '@xterm/xterm'
import { expect, it } from 'vitest'
import { characterAt, wordAt } from '../components/advanced/terminalCells'

async function terminalWith(text: string, cols = 20) {
  const term = new Terminal({ cols, rows: 6, allowProposedApi: true })
  await new Promise<void>((done) => term.write(text, done))
  return { term, word: (row: number, col: number) => {
    const { start, end } = wordAt(term, row * cols + col)
    return [start, end]
  } }
}

it('takes the word at the cell, a path as one', async () => {
  const { word } = await terminalWith('see src/a.ts (now)')
  expect(word(0, 6)).toEqual([4, 12])
  expect(word(0, 4)).toEqual([4, 12])
  expect(word(0, 11)).toEqual([4, 12])
  expect(word(0, 15)).toEqual([14, 17])
})

it('takes a bracket alone', async () => {
  const { word } = await terminalWith('see (now)')
  expect(word(0, 4)).toEqual([4, 5])
})

it('takes the nearest word of the row where there is no text', async () => {
  const { word } = await terminalWith('  one   two\r\n\r\nthree')
  expect(word(0, 0)).toEqual([2, 5])
  expect(word(0, 19)).toEqual([8, 11])
  // Nothing in this row, and it does not take one of another row.
  expect(word(1, 3)).toEqual([23, 24])
})

it('never cuts a wide character', async () => {
  const { term, word } = await terminalWith('a 日本 b')
  expect(characterAt(term, 3)).toEqual({ start: 2, end: 4 })
  expect(characterAt(term, 4)).toEqual({ start: 4, end: 6 })
  expect(word(0, 5)).toEqual([2, 6])
})

it('goes on over the end of a row only where the row wraps', async () => {
  const { word } = await terminalWith('abcdefghijklmno\r\nxyz', 10)
  expect(word(0, 9)).toEqual([0, 15])
  expect(word(1, 0)).toEqual([0, 15])
  const full = await terminalWith('abcdefghij\r\nxyz', 10)
  expect(full.word(0, 9)).toEqual([0, 10])
  expect(full.word(1, 0)).toEqual([10, 13])
})
