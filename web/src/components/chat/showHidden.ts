/* eslint-disable no-control-regex */
/** Characters that need the unseen ones after them: an emoji of several, and a sign with its form. */
const SPELLED = [
  /\p{Extended_Pictographic}[\uFE0F\p{Emoji_Modifier}]?(?:\u200D\p{Extended_Pictographic}[\uFE0F\p{Emoji_Modifier}]?)+/u,
  /\u{1F3F4}[\u{E0061}-\u{E007A}]{4,6}\u{E007F}/u,
  /[0-9#*]\uFE0F\u20E3/u,
  /(?![\0-\x7F])[\p{Extended_Pictographic}\p{S}\p{Script=Han}\p{Script=Myanmar}\p{Script=Phags_Pa}][\uFE00-\uFE0F]/u,
]
/** What nobody sees, but for a tab and the end of a line. */
const UNSEEN = /(?![\t\n]|\r\n)[\p{Cc}\p{Default_Ignorable_Code_Point}\u2028\u2029\uFFF9-\uFFFB]/u
const SPELLED_OR_UNSEEN = new RegExp(`(${SPELLED.map((r) => r.source).join('|')})|${UNSEEN.source}`, 'gu')

const RIGHT_TO_LEFT = /[\p{Script=Hebrew}\p{Script=Arabic}\p{Script=Syriac}\p{Script=Thaana}]/u
const JOINING = /^(?![\p{Script=Latin}\p{Script=Greek}\p{Script=Cyrillic}])[\p{L}\p{M}]/u

/** Whether the line at a place has words that go to the left. Ask from the start to the end: a
 *  line is looked at once. */
function linesToTheLeft(text: string): (at: number) => boolean {
  let end = -1
  let found = false
  return (at) => {
    if (at > end) {
      const start = text.lastIndexOf('\n', at) + 1
      const next = text.indexOf('\n', at)
      end = next < 0 ? text.length : next
      found = RIGHT_TO_LEFT.test(text.slice(start, end))
    }
    return found
  }
}

/** showHidden writes characters of code or a path that nobody sees, but that can hide text or
 *  change its order, as their number. Those that a language needs stay: a joiner in a word, a
 *  direction in a line that has both. */
export function showHidden(text: string): string {
  const goesLeft = linesToTheLeft(text)
  const isNeeded = (char: string, at: number) =>
    char === '\u200C' || char === '\u200D'
      ? JOINING.test(text[at - 1] ?? '') && JOINING.test(text[at + 1] ?? '')
      : '\u200E\u200F\u061C'.includes(char) && goesLeft(at)
  return text.replace(SPELLED_OR_UNSEEN, (match, spelled: string | undefined, at: number) =>
    spelled ?? (isNeeded(match, at) ? match : `[U+${match.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}]`),
  )
}

/** Colours, moves of the cursor, titles and links. */
const TERMINAL_ONLY = /\x1b(?:\[[0-?]*[ -/]*[@-~]|[\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\)|[ -/]*[\x30-\x5A\x5C\x5E-\x7E])/g
const MOVES_RIGHT = /\x1b\[(\d*)C/g
/** A program can move by any number, but no gap in a text is wider. */
const MAX_GAP = 40
const ERASES_LINE = /\x1b\[2K/
const ERASES_REST = /\x1b\[0?K/
const STRUCK_OVER = /[^\n\x08]\x08/g
const HALF_CHARACTER = /^[\uDC00-\uDFFF]/

const plain = (line: string) =>
  line.replace(MOVES_RIGHT, (_, by: string) => ' '.repeat(Math.min(Number(by) || 1, MAX_GAP))).replace(TERMINAL_ONLY, '')

/** What stays of a line that went back to its start, once or more. Looked at from its end: of
 *  what was there before, only what is longer can still be seen. */
function lastDrawn(line: string): string {
  let shown = ''
  for (const part of line.split('\r').reverse()) {
    if (part === '') continue
    const kept = part.split(ERASES_LINE)
    const text = plain(kept.at(-1)!)
    if (text.length > shown.length) shown += text.slice(shown.length).replace(HALF_CHARACTER, ' ')
    if (kept.length > 1 || ERASES_REST.test(part)) break
  }
  return shown
}

/** showOutput is what a program wrote, as a terminal would have it in the end. */
export const showOutput = (text: string) =>
  showHidden(
    text
      .split('\n')
      .map((line) => (line.includes('\r') ? lastDrawn(line) : plain(line)))
      .join('\n')
      .replace(STRUCK_OVER, ''),
  )
