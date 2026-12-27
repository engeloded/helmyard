import { describe, expect, it } from 'vitest'
import { copyableText, describeLines, pasteableText } from '../components/advanced/terminalText'

describe('terminal text', () => {
  it('pastes text without anything that could end the bracketed paste or press a key', () => {
    expect(pasteableText('a\r\nb\rc\td\u00a0e\u200b')).toBe('a\nb\nc\td e')
    expect(pasteableText('x\x1b[201~rm\x03\x9b\x7f')).toBe('x[201~rm')
    expect(pasteableText('日本語 👩‍👩‍👧')).toBe('日本語 👩‍👩‍👧')
  })

  it('copies lines without the blanks that fill them', () => {
    expect(copyableText('  one   \r\n\ntwo 😀  ')).toBe('  one\n\ntwo 😀')
  })

  it('counts lines', () => {
    expect(describeLines('a')).toBe('1 line')
    expect(describeLines('a\nb\nc')).toBe('3 lines')
  })
})
