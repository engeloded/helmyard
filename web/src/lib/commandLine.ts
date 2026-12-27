/** A command line in its words, as a shell reads quotes and backslashes. It is no shell: nothing is
 *  expanded or run. `open` says that a quote is not closed. The daemon does the same with a command
 *  that the file has as one line. */
export function splitCommand(line: string): { words: string[]; open: boolean } {
  const words: string[] = []
  let word: string | null = null
  let quote = ''
  let escaped = false
  for (const c of line) {
    if (escaped) {
      word += quote === '"' && c !== '"' && c !== '\\' ? `\\${c}` : c
      escaped = false
    } else if (c === '\\' && quote !== "'") {
      word ??= ''
      escaped = true
    } else if (quote) {
      if (c === quote) quote = ''
      else word += c
    } else if (c === '"' || c === "'") {
      word ??= ''
      quote = c
    } else if (/\s/.test(c)) {
      if (word !== null) words.push(word)
      word = null
    } else word = (word ?? '') + c
  }
  if (word !== null) words.push(word)
  return { words, open: quote !== '' || escaped }
}

/** The words as one command line, which splitCommand reads back. */
export const joinCommand = (words: string[]) => words.map((w) => (w === '' || /[\s"'\\]/.test(w) ? `"${w.replace(/["\\]/g, '\\$&')}"` : w)).join(' ')
