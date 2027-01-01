// A key with its modifiers, as text: "Mod+Shift+KeyD". Mod is Cmd on a Mac and Ctrl elsewhere, Ctrl is the
// Control key of a Mac, and the last part names a place on the keyboard as KeyboardEvent.code does.

type Pressed = Pick<KeyboardEvent, 'key' | 'code' | 'altKey' | 'shiftKey' | 'ctrlKey' | 'metaKey'> & Partial<Pick<KeyboardEvent, 'getModifierState'>>

const CODE = /^(?:Key[A-Z]|Digit\d|F(?:[1-9]|1[0-2])|Arrow(?:Left|Right|Up|Down)|Bracket(?:Left|Right)|Enter|Space|Tab|Backspace|Delete|Insert|Home|End|PageUp|PageDown|Slash|Backslash|IntlBackslash|Comma|Period|Semicolon|Quote|Backquote|Minus|Equal)$/

// Hebrew and Greek have signs that ASCII knows in the places of these letters.
const SIGNS_FOR_LETTERS: Record<string, string> = { KeyQ: '/;', KeyW: "'" }

/** The letter of a key, also where the keyboard types another alphabet; '' for a key that types no letter. */
export function letterOf({ key, code }: Pick<KeyboardEvent, 'key' | 'code'>): string {
  const typed = key.toLowerCase()
  if (/^[a-z]$/.test(typed)) return typed
  const place = /^Key([A-Z])$/.exec(code)?.[1].toLowerCase()
  // Any other sign of ASCII is what it says: on a Dvorak keyboard the comma is in the place of W.
  return place && (!/^[!-~]$/.test(typed) || SIGNS_FOR_LETTERS[code]?.includes(typed)) ? place : ''
}

const SIGNS: Record<string, string> = {
  BracketLeft: '[', BracketRight: ']', Slash: '/', Backslash: '\\', IntlBackslash: '<', Comma: ',', Period: '.', Semicolon: ';', Quote: "'", Backquote: '`', Minus: '-', Equal: '=',
}
const placeOf = (sign: string) => Object.keys(SIGNS).find((code) => SIGNS[code] === sign) ?? ''

// What a German, a Spanish or a French keyboard has in the place of a bracket, a slash or a digit. These
// zoom the page, and are never taken for the key that is there on an American one.
const ZOOM: Record<string, string> = { '+': 'Equal', '=': 'Equal', '-': 'Minus' }
const MOVED: Record<string, string> = { '[': 'BracketLeft', ']': 'BracketRight', '/': 'Slash' }

function codeOf(event: Pressed): string {
  const code = event.code || (event.key === ' ' ? 'Space' : event.key)
  if (code === 'NumpadEnter') return 'Enter'
  // Option and Alt write other characters, so with them only the place counts.
  if (event.altKey) return code
  const letter = letterOf(event)
  if (letter) return `Key${letter.toUpperCase()}`
  if (/^Numpad/.test(code)) return code
  if (Object.hasOwn(ZOOM, event.key)) return ZOOM[event.key]
  // Hebrew has the two brackets in each other's place, where the hand still looks for them.
  if (Object.hasOwn(MOVED, event.key) && !code.startsWith('Bracket')) return MOVED[event.key]
  if (event.key === '/') return 'Slash'
  // A sign in the place of a letter, as on a Dvorak keyboard.
  return code.startsWith('Key') ? placeOf(event.key) : code
}

/** What was pressed, or null for something that no command can have: a modifier alone, the Windows key, a
 *  character written with AltGr. */
export function chordOf(event: Pressed, mac: boolean): string | null {
  if (!mac && (event.metaKey || event.getModifierState?.('AltGraph'))) return null // Firefox on a Mac calls Option AltGraph
  const code = codeOf(event)
  if (!CODE.test(code)) return null
  const mod = mac ? event.metaKey : event.ctrlKey
  return [mod && 'Mod', mac && event.ctrlKey && 'Ctrl', event.altKey && 'Alt', event.shiftKey && 'Shift', code].filter(Boolean).join('+')
}

/** The modifiers that are held, to show them before the key comes. */
export const heldOf = (event: Pressed, mac: boolean): string[] =>
  [(mac ? event.metaKey : event.ctrlKey) && 'Mod', mac && event.ctrlKey && 'Ctrl', event.altKey && 'Alt', event.shiftKey && 'Shift'].filter((held) => typeof held === 'string')

export const isChord = (chord: string, mac: boolean): boolean => {
  const parts = /^(?:Mod\+)?(Ctrl\+)?(?:Alt\+)?(?:Shift\+)?([^+]+)$/.exec(chord)
  return parts !== null && CODE.test(parts[2]) && (mac || !parts[1])
}

export const partsOf = (chord: string) => {
  const parts = chord.split('+')
  return { modifiers: parts.slice(0, -1), code: parts[parts.length - 1] }
}

const SYMBOLS: Record<string, string> = {
  Mod: '⌘', Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Enter: '↩', ArrowLeft: '←', ArrowRight: '→', ArrowUp: '↑', ArrowDown: '↓', Tab: '⇥', Backspace: '⌫', Delete: '⌦',
}
const MAC_WORDS: Record<string, string> = { Mod: 'Command', Ctrl: 'Control', Alt: 'Option' }
const WORDS: Record<string, string> = {
  Mod: 'Ctrl', ArrowLeft: 'Left', ArrowRight: 'Right', ArrowUp: 'Up', ArrowDown: 'Down', PageUp: 'Page Up', PageDown: 'Page Down',
}
const plain = (part: string) => SIGNS[part] ?? part.replace(/^(?:Key|Digit)(?=.$)/, '')

/** How keys are written on the user's keyboard. */
export const printKeys = (parts: readonly string[], mac: boolean) =>
  mac ? parts.map((part) => SYMBOLS[part] ?? WORDS[part] ?? plain(part)).join('') : parts.map((part) => WORDS[part] ?? plain(part)).join('+')
export const printChord = (chord: string, mac: boolean) => printKeys(chord.split('+'), mac)

/** The same in words, for a screen reader and for a search. */
export const sayChord = (chord: string, mac: boolean) =>
  chord.split('+').map((part) => (mac ? MAC_WORDS[part] : undefined) ?? WORDS[part] ?? plain(part)).join('+')
