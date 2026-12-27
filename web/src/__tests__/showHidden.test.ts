import { afterEach, describe, expect, it } from 'vitest'
import { showHidden, showOutput } from '@/components/chat/showHidden'

describe('characters that nobody sees', () => {
  it.each([
    ['an override', 'a\u202Eb', 'a[U+202E]b'],
    ['an isolate', 'שלום \u2066x', 'שלום [U+2066]x'],
    ['nothing in the middle of a word', 'pass\u200Bword pass\u200Dword', 'pass[U+200B]word pass[U+200D]word'],
    ['a direction where all goes one way', 'if x\u200F {', 'if x[U+200F] {'],
    ['a control character', 'a\u0000\u001Bb\tc\nd\r\ne', 'a[U+0000][U+001B]b\tc\nd\r\ne'],
    ['a form where nothing takes one', 'pass\uFE0Fword =\uFE0F= 1\uFE0F ❤\uFE0F\uFE0F', 'pass[U+FE0F]word =[U+FE0F]= 1[U+FE0F] ❤\uFE0F[U+FE0F]'],
    ['no form of a sign', '葛\uFE00 ∩\uFE00 ✔\uFE0E', '葛\uFE00 ∩\uFE00 ✔\uFE0E'],
    ['no direction among Hebrew', 'echo "שלום!\u200F" \u200Ex', 'echo "שלום!\u200F" \u200Ex'],
    ['no joiner in a Persian or Hindi word', 'می\u200Cخواهم क्\u200Dष', 'می\u200Cخواهم क्\u200Dष'],
    ['no part of an emoji', '👩\u200D💻 👍🏽 ❤\uFE0F 1\uFE0F\u20E3 🏴\u{E0067}\u{E0062}\u{E0065}\u{E006E}\u{E0067}\u{E007F}', '👩\u200D💻 👍🏽 ❤\uFE0F 1\uFE0F\u20E3 🏴\u{E0067}\u{E0062}\u{E0065}\u{E006E}\u{E0067}\u{E007F}'],
    ['words in tags', 'a\u{E0068}\u{E0069}', 'a[U+E0068][U+E0069]'],
  ])('marks %s', (_, text, want) => expect(showHidden(text)).toBe(want))
})

describe('what a program wrote', () => {
  it.each([
    ['colours', '\u001B[1;31mFAIL\u001B[0m a \u001B[38:5:9mb\u001B[m', 'FAIL a b'],
    ['a cursor, a title and a link', '\u001B[2J\u001B[H\u001B]0;title\u0007x \u001B]8;;http://a\u001B\\link\u001B]8;;\u001B\\ \u001B(By\u001B7', 'x link y'],
    ['line ends of Windows', 'a\r\nb\r\r\nc', 'a\nb\nc'],
    ['a progress bar', '10%\r50%\r100%\ndone\r', '100%\ndone'],
    ['a shorter line over a longer one', 'Loading all\rOK', 'OKading all'],
    ['a line that was erased', 'Loading all\r\u001B[KOK\nLoading\u001B[2K\rDone', 'OK\nDone'],
    ['a gap', 'a\u001B[3Cb\u001B[Cc', 'a   b c'],
    ['an emoji that is half written over', '🚀🚀 go\rabc', 'abc  go'],
    ['bold as a printer has it', 'N\bNA\bAME', 'NAME'],
    ['what can deceive', 'a\u202Eb \u0003', 'a[U+202E]b [U+0003]'],
  ])('shows %s as a terminal does', (_, text, want) => expect(showOutput(text)).toBe(want))
})

describe('a long text', () => {
  const MIB = 1 << 20
  const real = { slice: String.prototype.slice, indexOf: String.prototype.indexOf, lastIndexOf: String.prototype.lastIndexOf, test: RegExp.prototype.test }
  afterEach(() => {
    Object.assign(String.prototype, { slice: real.slice, indexOf: real.indexOf, lastIndexOf: real.lastIndexOf })
    RegExp.prototype.test = real.test
  })

  /** How many characters were cut out, searched or tested. */
  function work(run: () => void): number {
    let done = 0
    String.prototype.slice = function (this: string, ...at) {
      const cut = real.slice.apply(this, at)
      done += cut.length + 1
      return cut
    }
    String.prototype.indexOf = function (what, from = 0) {
      const at = real.indexOf.call(this, what, from)
      done += (at < 0 ? this.length : at) - from + 1
      return at
    }
    String.prototype.lastIndexOf = function (this: string, what, from = this.length) {
      const at = real.lastIndexOf.call(this, what, from)
      done += from - at + 1
      return at
    }
    RegExp.prototype.test = function (text) {
      done += text.length + 1
      return real.test.call(this, text)
    }
    run()
    return done
  }

  it.each([
    ['returns', '\r'],
    ['returns with text', 'ab\r'],
    ['returns with more and more to keep', 'x'.repeat(500) + '\r'],
    ['lines of Windows', 'ab\r\n'],
    ['directions without Hebrew', '\u200F'],
    ['directions with Hebrew', 'ש\u200F'],
    ['joiners', '\u200D'],
    ['forms', '❤\uFE0F\uFE0F'],
    ['emoji', '👩\u200D'],
    ['escapes that never end', '\u001B]'],
    ['moves', '\u001B[999999999C'],
  ])('of %s takes work in step with its length', (_, piece) => {
    const text = piece.repeat(Math.ceil(MIB / piece.length))
    let out = ''
    expect(work(() => { out = showOutput(text) })).toBeLessThan(20 * text.length)
    expect(out.length).toBeLessThan(20 * text.length)
  })
})
