import type { Value } from './configText'

// How a new value is written, so that the daemon's YAML reader and the page's take it for the same.

/** What needs no quotes: starts like a word or a path, and holds no mark of YAML's. */
const PLAIN = /^(?:[A-Za-z_/]|~\/|-{1,2}(?=[A-Za-z]))(?:[A-Za-z0-9_./@=+~$-]| (?=[^\s#])|:(?=[^\s]))*$/
/** Words that some reader takes for something else than text. "off" is a value of the file. */
const TAKEN = /^(?:true|false|null|yes|no|on|y|n)$/i

const quoted = (text: string) =>
  JSON.stringify(text).replace(/[\u007f-\u009f\u2028\u2029\ufeff]/g, (c) => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'))

/** A text on one line. */
export const scalarText = (text: string): string => (PLAIN.test(text) && !TAKEN.test(text) ? text : quoted(text))

/** Several lines as a block. One that cannot be shown that way is quoted. */
function blockText(text: string, indent: string): string | null {
  // eslint-disable-next-line no-control-regex
  if (!text.includes('\n') || /^\s|\s$|[^\S\n]\n|[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u2028\u2029\ufeff]/.test(text)) return null
  return `|-\n${text.split('\n').map((line) => (line ? indent + line : '')).join('\n')}`
}

/** A value behind its key; `indent` is that of lines under the key, absent inside braces. */
export function valueText(value: Value, indent?: string): string {
  if (typeof value === 'string') return (indent !== undefined && blockText(value, indent)) || scalarText(value)
  if (Array.isArray(value)) return `[${value.map((item) => valueText(item)).join(', ')}]`
  if (value instanceof Map) {
    if (value.size === 0) return '{}'
    return `{ ${[...value].map(([key, item]) => `${scalarText(key)}: ${valueText(item)}`).join(', ')} }`
  }
  return String(value)
}
