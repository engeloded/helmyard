import { isMap, isScalar, isSeq, Lexer, parseDocument, type Document, type Pair, type Scalar, type YAMLMap, type YAMLSeq } from 'yaml'
import { scalarText, valueText } from './yamlWords'

// The settings form works on the text of the configuration file. The text is the user's own, so a
// change replaces only the words it is about: comments, blank lines and the way things are written
// stay. Where a place is written in a way this does not know, the YAML library writes the file
// anew, comments included. Each change is read back, and one that did not do exactly what was
// asked, or lost a comment, is not made.

/** A group is a Map, since an object would not keep the order of names such as "1". */
export type Value = string | number | boolean | null | Value[] | Group
export type Group = Map<string, Value>
export type Path = readonly string[]

/** Under these, the user names the entries. */
export const NAMED = ['agents', 'projects', 'actions'] as const
export type Named = (typeof NAMED)[number]

type Node = Scalar | YAMLMap | YAMLSeq
type Entry = Pair<Scalar, Node | null>

const isNamedEntry = (path: Path) => path.length === 2 && (NAMED as readonly string[]).includes(path[0])
const keyOf = (pair: Entry) => String(pair.key.source ?? pair.key.value)
const entriesOf = (map: YAMLMap) => map.items as Entry[]
const find = (map: YAMLMap, name: string) => entriesOf(map).findIndex((pair) => keyOf(pair) === name)

class Unknown extends Error {}

function toValue(node: unknown): Value {
  if (node === null) return null
  if (isMap(node)) {
    return new Map(
      entriesOf(node).map((pair) => {
        if (!isScalar(pair.key)) throw new Unknown()
        return [keyOf(pair), toValue(pair.value)]
      }),
    )
  }
  if (isSeq(node)) return node.items.map(toValue)
  if (!isScalar(node)) throw new Unknown()
  if (typeof node.value === 'string' || typeof node.value === 'boolean' || node.value === null) return node.value
  return node.source ?? String(node.value) // a number is the word that was written
}

function parse(text: string): { doc: Document; root: Group } | null {
  const doc = parseDocument(text)
  if (doc.errors.length > 0 || (doc.contents !== null && !isMap(doc.contents) && !(isScalar(doc.contents) && doc.contents.value === null))) return null
  try {
    const root = toValue(doc.contents)
    return { doc, root: root instanceof Map ? root : new Map() }
  } catch (error) {
    if (error instanceof Unknown) return null
    throw error
  }
}

/** What the text says, or null where the form cannot show it. */
export const readConfig = (text: string): Group | null => parse(text)?.root ?? null

export function valueAt(root: Group | null, path: Path): Value | undefined {
  let value: Value | undefined = root ?? undefined
  for (const name of path) value = value instanceof Map ? value.get(name) : undefined
  return value
}

/** The comments of a text, in its order. */
export function commentsOf(text: string): string[] {
  const out: string[] = []
  let last = ''
  for (const token of new Lexer().lex(text)) {
    // This mark says that a value follows, which may start with # inside a block.
    if (token.startsWith('#') && last !== '\u001f') out.push(token.trimEnd())
    last = token
  }
  return out
}

export function same(a: Value | undefined, b: Value | undefined): boolean {
  if (a instanceof Map) return b instanceof Map && a.size === b.size && same([...a.keys()], [...b.keys()]) && [...a].every(([key, value]) => same(value, b.get(key)))
  if (Array.isArray(a)) return Array.isArray(b) && a.length === b.length && a.every((item, i) => same(item, b[i]))
  // A number that was written is read back as its word.
  if (typeof a === 'number' || typeof b === 'number') return String(a) === String(b)
  return a === b
}

// --- Places in the text ---

const lineStart = (text: string, at: number) => text.lastIndexOf('\n', at - 1) + 1
/** Behind the line end of the line that `at` is on. */
const lineEnd = (text: string, at: number) => {
  const end = text.indexOf('\n', at)
  return end < 0 ? text.length : end + 1
}
const splice = (text: string, from: number, to: number, put: string) => text.slice(0, from) + put + text.slice(to)

/** Where a node's own words are, without the line end that a block takes along. */
function span(text: string, node: Node): [number, number] {
  const [from, to] = node.range!
  let end = to
  while (end > from && /\s/.test(text[end - 1])) end--
  return [from, end]
}

const pairStart = (pair: Entry) => pair.key.range![0]
function pairEnd(text: string, pair: Entry): number {
  if (!pair.value) return pair.key.range![1]
  if (isMap(pair.value) && !pair.value.flow) return pairEnd(text, entriesOf(pair.value).at(-1)!)
  if (isSeq(pair.value) && !pair.value.flow) return span(text, pair.value.items.at(-1) as Node)[1]
  return Math.max(span(text, pair.value)[1], pair.key.range![1])
}

/** The lines of a pair of a block, with the comment at its end. */
const pairLines = (text: string, pair: Entry): [number, number] => [lineStart(text, pairStart(pair)), lineEnd(text, pairEnd(text, pair))]

const indentOf = (text: string, at: number) => {
  const indent = text.slice(lineStart(text, at), at)
  if (indent.trim() !== '') throw new Unknown() // such as a mapping behind a dash
  return indent
}

/** The parts between the brackets of a collection on one line. */
function flowParts(text: string, node: YAMLMap | YAMLSeq): { parts: string[]; write: (parts: string[]) => string } {
  const [from, to] = span(text, node)
  const source = text.slice(from, to)
  if (source.includes('\n')) throw new Unknown()
  const pad = /^.\s/.test(source) ? ' ' : ''
  const parts = isMap(node)
    ? entriesOf(node).map((pair) => text.slice(pairStart(pair), pairEnd(text, pair)))
    : node.items.map((item) => text.slice(...span(text, item as Node)))
  return { parts, write: (next) => splice(text, from, to, next.length === 0 ? source[0] + source.at(-1) : source[0] + pad + next.join(', ') + pad + source.at(-1)) }
}

const ended = (text: string) => (text === '' || text.endsWith('\n') ? text : text + '\n')

// --- One change of the text ---

function replaceList(text: string, list: YAMLSeq, next: Value[]): string {
  const items = list.items as Node[]
  const old = items.map(toValue)
  if (list.flow) {
    const { parts, write } = flowParts(text, list)
    return write(next.map((value) => (old.findIndex((o) => same(o, value)) >= 0 ? parts[old.findIndex((o) => same(o, value))] : valueText(value))))
  }
  let head = 0
  while (head < old.length && head < next.length && same(old[head], next[head])) head++
  let tail = 0
  while (tail < old.length - head && tail < next.length - head && same(old[old.length - 1 - tail], next[next.length - 1 - tail])) tail++
  const gone = items.slice(head, old.length - tail)
  const come = next.slice(head, next.length - tail)
  const both = Math.min(gone.length, come.length)
  // From the end of the text to its start, so that the places stay right.
  let out = text
  const indent = text.slice(lineStart(text, items[0].range![0]), items[0].range![0])
  if (!/^\s*-\s+$/.test(indent)) throw new Unknown()
  if (come.length > both) {
    const put = come.slice(both).map((value) => indent + valueText(value) + '\n').join('')
    const before = items[head + both - 1]
    const at = before ? lineEnd(text, span(text, before)[1]) : lineStart(text, items[0].range![0])
    out = ended(out.slice(0, at)) + put + out.slice(at)
  }
  for (const item of gone.slice(both).reverse()) out = dropLines(out, lineStart(text, item.range![0]), lineEnd(text, span(text, item)[1]))
  for (let i = both - 1; i >= 0; i--) out = splice(out, ...span(text, gone[i]), valueText(come[i]))
  return out
}

/** Takes lines out and leaves their comments, each on a line of its own. */
function dropLines(text: string, from: number, to: number, keep = true): string {
  const lines = text.slice(from, to)
  const indent = /^[ \t]*/.exec(lines)![0]
  return splice(text, from, to, keep ? commentsOf(lines).map((comment) => `${indent}${comment}\n`).join('') : '')
}

function addPair(text: string, map: YAMLMap, name: string, value: Value): string {
  if (map.flow) {
    const { parts, write } = flowParts(text, map)
    return write([...parts, `${scalarText(name)}: ${valueText(value)}`])
  }
  const last = entriesOf(map).at(-1)!
  const indent = indentOf(text, pairStart(last))
  const at = pairLines(text, last)[1]
  return ended(text.slice(0, at)) + blockPair(indent, name, value) + text.slice(at)
}

/** A pair on lines of its own. */
function blockPair(indent: string, name: string, value: Value): string {
  const head = `${indent}${scalarText(name)}:`
  if (value instanceof Map && value.size > 0) return `${head}\n${[...value].map(([key, v]) => blockPair(indent + '  ', key, v)).join('')}`
  return `${head} ${valueText(value, indent + '  ')}\n`
}

function change(text: string, doc: Document, path: Path, value: Value | undefined, keepComments: boolean): string {
  if (!isMap(doc.contents)) {
    if (value === undefined) return text
    return ended(text) + blockPair('', path[0], nested(path.slice(1), value))
  }
  let map = doc.contents as YAMLMap
  for (let depth = 0; ; depth++) {
    const at = find(map, path[depth])
    const isLast = depth === path.length - 1
    if (at < 0) return value === undefined ? text : addPair(text, map, path[depth], nested(path.slice(depth + 1), value))
    const pair = entriesOf(map)[at]
    if (!isLast && isMap(pair.value)) {
      map = pair.value
      continue
    }
    if (value !== undefined) return replace(text, map, pair, nested(path.slice(depth + 1), value))
    if (!isLast) return text
    if (map.items.length > 1) {
      if (!map.flow) return dropLines(text, ...pairLines(text, pair), keepComments)
      const { parts, write } = flowParts(text, map)
      return write(parts.filter((_, i) => i !== at))
    }
    // Its group goes along, but an agent, a project or an action stays.
    const above = path.slice(0, depth)
    if (depth === 0) return dropLines(text, ...pairLines(text, pair), keepComments)
    if (!isNamedEntry(above)) {
      if (keepComments || map.flow) return change(text, doc, above, undefined, true)
      // The entry goes with its comments first; those of the group around it stay.
      const rest = dropLines(text, ...pairLines(text, pair), false)
      return change(rest, parseDocument(rest), above, undefined, true)
    }
    const owner = doc.getIn(above.slice(0, -1)) as YAMLMap
    const named = entriesOf(owner)[find(owner, above.at(-1)!)]
    return replace(text, owner, named, new Map())
  }
}

function replace(text: string, map: YAMLMap, pair: Entry, value: Value): string {
  const old = pair.value
  if (isSeq(old) && Array.isArray(value) && value.length > 0 && old.items.length > 0) return replaceList(text, old, value)
  const end = pair.key.range![1]
  if (old === null || old.range![0] === old.range![1]) {
    // "key:" without a value
    const colon = text.indexOf(':', end) + 1
    if (colon === 0 || text.slice(end, colon - 1).trim() !== '') throw new Unknown()
    return splice(text, colon, colon, ' ' + valueText(value))
  }
  const isBlock = (isMap(old) || isSeq(old)) && !old.flow
  const [from, to] = [span(text, old)[0], isBlock ? pairEnd(text, pair) : span(text, old)[1]]
  const indent = map.flow ? undefined : indentOf(text, pairStart(pair)) + '  '
  return splice(text, isBlock ? text.indexOf(':', end) + 1 : from, to, (isBlock ? ' ' : '') + valueText(value, indent))
}

const nested = (path: Path, value: Value): Value => path.reduceRight<Value>((inner, name) => new Map([[name, inner]]), value)

// --- What a change should come to ---

function changed(root: Group, path: Path, value: Value | undefined): Group {
  const [name, ...rest] = path
  const next = new Map(root)
  if (rest.length === 0) {
    if (value === undefined) next.delete(name)
    else next.set(name, value)
    return next
  }
  const inner = root.get(name)
  if (value === undefined && !(inner instanceof Map)) return next
  const made = changed(inner instanceof Map ? inner : new Map(), rest, value)
  if (made.size === 0) next.delete(name)
  else next.set(name, made)
  return next
}

/** As `changed`, but an entry that the user named stays when its last key goes. */
function wanted(root: Group, path: Path, value: Value | undefined): Group {
  const next = changed(root, path, value)
  if (value !== undefined || path.length < 3 || !isNamedEntry(path.slice(0, 2)) || valueAt(root, path) === undefined) return next
  return valueAt(next, path.slice(0, 2)) !== undefined ? next : ordered(root, changed(next, path.slice(0, 2), new Map()))
}

/** The same names in the order they had. */
function ordered(like: Group, group: Group): Group {
  const keys = [...like.keys(), ...group.keys()].filter((key, i, all) => group.has(key) && all.indexOf(key) === i)
  return new Map(
    keys.map((key) => {
      const [old, now] = [like.get(key), group.get(key)!]
      return [key, old instanceof Map && now instanceof Map ? ordered(old, now) : now]
    }),
  )
}

function checked(before: string, after: string, want: Group, keepComments: boolean): boolean {
  const got = readConfig(after)
  if (!got || !same(got, want)) return false
  const left = commentsOf(after)
  return !keepComments || commentsOf(before).every((comment) => {
    const at = left.indexOf(comment)
    if (at >= 0) left.splice(at, 1)
    return at >= 0
  })
}

const plain = (value: Value): unknown =>
  value instanceof Map ? new Map([...value].map(([key, v]) => [key, plain(v)])) : Array.isArray(value) ? value.map(plain) : value

/** The library's own way, which may write the file a little differently. */
function rewritten(doc: Document, path: Path, value: Value | undefined): string {
  if (value === undefined) {
    let gone = path
    const alone = (p: Path) => p.length > 1 && !isNamedEntry(p.slice(0, -1)) && (doc.getIn(p.slice(0, -1)) as YAMLMap | undefined)?.items?.length === 1
    while (alone(gone)) gone = gone.slice(0, -1)
    doc.deleteIn(gone)
  } else {
    const old = doc.getIn(path)
    if (isSeq(old) && Array.isArray(value)) {
      // Item by item, since a comment belongs to its item.
      for (let i = old.items.length - 1; i >= value.length; i--) old.delete(i)
      value.forEach((item, i) => {
        const was = i < old.items.length ? old.items[i] : undefined
        if (was !== undefined && same(toValue(was), item)) return
        const alike = isMap(was) && item instanceof Map && same([...(toValue(was) as Group).keys()], [...item.keys()])
        // Key by key, since a comment can be behind each.
        if (alike) for (const [key, inner] of item) was.set(key, plain(inner))
        else old.set(i, plain(item))
      })
    } else {
      doc.setIn(path, doc.createNode(plain(value)))
    }
  }
  return doc.toString({ lineWidth: 0 })
}

/** The change could not be made in the text as it is written. */
export class CannotEdit extends Error {
  constructor() {
    super('This is written in a way that the form cannot change safely. Change it in the text.')
  }
}

function edit(text: string, path: Path, value: Value | undefined, keepComments = true): string {
  const before = parse(text)
  if (!before) throw new CannotEdit()
  if (value === undefined ? valueAt(before.root, path) === undefined : same(valueAt(before.root, path), value)) return text
  const want = wanted(before.root, path, value)
  for (const way of [() => change(text, before.doc, path, value, keepComments), () => rewritten(parseDocument(text), path, value)]) {
    try {
      const after = way()
      if (checked(text, after, want, keepComments)) return after
    } catch {
      // The next way may do it.
    }
  }
  throw new CannotEdit()
}

/** The text with a key set, or taken away with undefined. */
export const setValue = (text: string, path: Path, value: Value | undefined): string => edit(text, path, value)

export const addEntry = (text: string, group: Named, name: string, value: Group): string => edit(text, [group, name], value)

/** The comments inside an entry go with it. */
export const removeEntry = (text: string, group: Named, name: string): string => edit(text, [group, name], undefined, false)

/** Changes places with the entry before (-1) or after (1). */
export function moveEntry(text: string, group: Named, name: string, by: -1 | 1): string {
  const before = parse(text)
  const map = before?.doc.get(group)
  if (!before || !isMap(map)) throw new CannotEdit()
  const at = find(map, name)
  const first = Math.min(at, at + by)
  if (at < 0 || first < 0 || first + 1 >= map.items.length) return text
  let after: string
  if (map.flow) {
    const { parts, write } = flowParts(text, map)
    after = write(parts.map((part, i) => (i === first ? parts[i + 1] : i === first + 1 ? parts[i - 1] : part)))
  } else {
    const [a, b] = [first, first + 1].map((i) => {
      const [from, to] = pairLines(text, entriesOf(map)[i])
      const floor = i === 0 ? lineEnd(text, before.doc.contents ? pairStart(entriesOf(before.doc.contents as YAMLMap)[find(before.doc.contents as YAMLMap, group)]) : 0) : pairLines(text, entriesOf(map)[i - 1])[1]
      return [withLead(text, from, floor), to] as const
    })
    after = text.slice(0, a[0]) + ended(text.slice(...b)) + text.slice(a[1], b[0]) + text.slice(...a) + text.slice(b[1])
  }
  const names = [...(before.root.get(group) as Group)]
  names.splice(first, 2, names[first + 1], names[first])
  if (!checked(text, after, new Map([...before.root, [group, new Map(names)]]), true)) throw new CannotEdit()
  return after
}

/** The start of the comment lines right above a line. */
function withLead(text: string, from: number, floor: number): number {
  let at = from
  while (at > floor && /^\s*#/.test(text.slice(lineStart(text, at - 1), at))) at = lineStart(text, at - 1)
  return at
}
