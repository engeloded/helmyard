import { isChord, partsOf, printChord } from './chord'
import { FIXED, isKeyCommand, SHORTCUTS, shortcutOf, type Key, type KeyCommand, type Shortcut } from './registry'
import { warningOf } from './taken'

export type Keyboard = 'mac' | 'other'
/** What the user changed, and nothing else. An empty list is a command without keys. */
export type Changed = Partial<Record<KeyCommand, readonly Key[]>>

type When = 'app' | 'page' | 'terminal' | null

export function readKey(key: Key): { when: When; chord: string } {
  const [, word, chord] = /^(?:(app|page|terminal):)?(.*)$/.exec(key)!
  return { when: (word as When | undefined) ?? null, chord }
}
export const chordIn = (key: Key) => readKey(key).chord

/** What is kept as the user's changes, read again: only commands and keys that there are. */
export function readChanged(raw: unknown, keyboard: Keyboard): Changed {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) return {}
  const isKey = (key: unknown): key is Key => typeof key === 'string' && isChord(chordIn(key), keyboard === 'mac')
  return Object.fromEntries(Object.entries(raw).filter(([id, keys]) => isKeyCommand(id) && Array.isArray(keys)).map(([id, keys]) => [id, (keys as unknown[]).filter(isKey)]))
}

export const keysOf = (id: KeyCommand, changed: Changed, keyboard: Keyboard): readonly Key[] => changed[id] ?? shortcutOf(id)[keyboard]

export interface Here {
  installed: boolean
  /** The focus is in a terminal, whose program has uses of its own for some keys. */
  terminal: boolean
}

export const counts = (key: Key, { installed, terminal }: Here): boolean => {
  const { when } = readKey(key)
  return when === null || (when === 'app' ? installed : (when === 'terminal') === terminal)
}

export const hasChord = (keys: readonly Key[], chord: string, here: Here) => keys.some((key) => chordIn(key) === chord && counts(key, here))

/** VS Code has uses of its own for most keys. It leaves those with Alt, but neither its Cmd and Ctrl keys nor
 *  the arrows. */
export const leftByEditor = (chord: string) => {
  const { modifiers, code } = partsOf(chord)
  return modifiers.includes('Alt') && !modifiers.includes('Mod') && !code.startsWith('Arrow')
}

const meet = (a: Key, b: Key) => {
  const [one, two] = [readKey(a), readKey(b)]
  return one.chord === two.chord && !(one.when !== two.when && [one, two].every(({ when }) => when === 'page' || when === 'terminal'))
}

/** The commands that have a key already, those of the same place apart from the others, which may share it. */
export function usersOf(key: Key, id: KeyCommand, changed: Changed, keyboard: Keyboard): { same: Shortcut[]; elsewhere: Shortcut[] } {
  const { place } = shortcutOf(id)
  const all = SHORTCUTS.filter((one) => one.id !== id && keysOf(one.id, changed, keyboard).some((other) => meet(other, key)))
  return { same: all.filter((one) => one.place === place), elsewhere: all.filter((one) => one.place !== place) }
}

export const fixedUseOf = (chord: string, keyboard: Keyboard) => FIXED.find((one) => one[keyboard].includes(chord))?.title

/** Why no command can have these keys, if so. */
export function refusalOf(chord: string, keyboard: Keyboard): string | null {
  const fixed = fixedUseOf(chord, keyboard)
  if (fixed) return `This is always ${fixed}.`
  const { modifiers, code } = partsOf(chord)
  if (/^F\d+$/.test(code) || modifiers.some((one) => one !== 'Shift')) return null
  return keyboard === 'mac' ? 'Add ⌘, ⌃ or ⌥, or use F1 to F12.' : 'Add Ctrl or Alt, or use F1 to F12.'
}

/** The keys of a command with one more. A chord that it has under some condition gets free of it. */
export const withKey = (keys: readonly Key[], chord: string): Key[] => [...keys.filter((key) => chordIn(key) !== chord), chord]
export const withoutChord = (keys: readonly Key[], chord: string): Key[] => keys.filter((key) => chordIn(key) !== chord)

/** What changes when a command gets a key, and loses it where another one in the same place had it. */
export function addition(id: KeyCommand, chord: string, changed: Changed, keyboard: Keyboard): Changed {
  const taken = usersOf(chord, id, changed, keyboard).same.map((one) => [one.id, withoutChord(keysOf(one.id, changed, keyboard), chord)] as const)
  return Object.fromEntries([...taken, [id, withKey(keysOf(id, changed, keyboard), chord)]])
}

export const titlesOf = (all: readonly Shortcut[]) => all.map((one) => `“${one.title}”`).join(' and ')

/** What the user should know of the keys of a command: whom the ones that they gave it are in the way of, and
 *  which another command has as well, as after a reset. */
export function notesOn(shortcut: Shortcut, changed: Changed, keyboard: Keyboard): string[] {
  const keys = keysOf(shortcut.id, changed, keyboard)
  const write = (key: Key) => printChord(chordIn(key), keyboard === 'mac')
  return keys.flatMap((key) => {
    const { same, elsewhere } = usersOf(key, shortcut.id, changed, keyboard)
    const isOwn = !shortcut[keyboard].includes(key)
    const warning = isOwn ? warningOf(chordIn(key), keyboard) : null
    return [
      ...(warning ? [`${write(key)}: ${warning}`] : []),
      ...(isOwn && elsewhere.length > 0 ? [`${write(key)} is also ${titlesOf(elsewhere)}. Where both could act, only one does.`] : []),
      ...(same.length > 0 ? [`${write(key)} is also ${titlesOf(same)}. Only one of them gets it.`] : []),
    ]
  })
}
